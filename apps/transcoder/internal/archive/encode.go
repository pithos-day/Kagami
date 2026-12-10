package archive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/encoding"
	"github.com/pithos-day/kagami/apps/transcoder/internal/epgstation"
	"github.com/pithos-day/kagami/apps/transcoder/internal/tailbuf"
	"github.com/pithos-day/kagami/apps/transcoder/internal/tsreadex"
)

const (
	videoFile    = "video.mp4"
	captionsTemp = "captions.ts"
	// mp4 の長さが TS とこれ以上ずれたら失敗とみなす（秒と割合の大きいほう）
	durationToleranceSeconds = 10
	durationToleranceRatio   = 0.01
)

type result struct {
	captions int
	subAudio bool
	duration float64
	// mp4 の先頭の放送時刻（ミリ秒）。分からなければ 0
	videoStartAt int64
	// 途切れを埋めた黒い画面の区間（mp4 の先頭からの秒）
	gaps [][2]float64
}

// encode は TS を読みながら、mp4（映像と主音声）、副音声、字幕のデータを同時に作り、確かめてから EPGStation に登録する
func (m *Manager) encode(ctx context.Context, req Request, dir string, progress func(float64)) (result, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return result{}, err
	}
	if req.Source == SourceRawTS {
		return m.encodeRaw(ctx, req, dir, progress)
	}
	videoURL := m.epgStationURL + "/api/videos/" + strconv.FormatInt(req.VideoFileID, 10)
	// 録画を追いかけるときは、録画の先頭の放送時刻を見積もる（録画の再生で時刻を合わせるのに使う）
	fileStart := m.recordingStart(ctx, req, videoURL)
	// 番組の途中から始まった録画なら、その前を視聴した分を先頭につなげる
	pre := m.preparePrefix(ctx, req, videoURL, dir, fileStart)
	if pre.ok() {
		// 視聴した TS と録画の先頭を照らし合わせたので、見積もりより正確
		fileStart = pre.recordingStart
	}
	if !fileStart.IsZero() {
		m.update(req.RecordedID, func(s *Status) { s.TSStartAt = fileStart.UnixMilli() })
	}
	mainStart := fileStart
	if pre.ok() {
		mainStart = pre.start
	}
	// それより前にも視聴した受信があれば、間を黒で埋めて前につなげる
	before := m.holdEarlier(ctx, req, mainStart)
	defer before.Close()
	res, err := m.encodeWith(ctx, req, dir, videoURL, pre, before, mainStart, progress)
	// 前に足したせいで失敗したかもしれないので、録画だけでもう一度エンコードする（録画の mp4 を失わないように）
	var upErr uploadError
	if err != nil && pre.ok() && ctx.Err() == nil && !errors.As(err, &upErr) {
		m.logger.Warn("視聴した分を前に足したエンコードが失敗したので、録画だけでやり直します", "recordedId", req.RecordedID, "err", err)
		// ffmpeg は出力があると上書きせずに止まるので、途中までの出力を消しておく
		for _, name := range []string{pre.path, filepath.Join(dir, videoFile), filepath.Join(dir, SubAudioFile), filepath.Join(dir, captionsTemp), filepath.Join(dir, earlierDir)} {
			_ = os.RemoveAll(name)
		}
		res, err = m.encodeWith(ctx, req, dir, videoURL, prefix{}, before, fileStart, progress)
	}
	return res, err
}

// startMillis は t のミリ秒。ゼロなら 0（分からない）
func startMillis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// uploadError は EPGStation への登録の失敗（エンコードはできている）
type uploadError struct{ err error }

func (e uploadError) Error() string { return e.err.Error() }
func (e uploadError) Unwrap() error { return e.err }

// encodeWith は pre を前に足して（空なら録画だけを）エンコードする。before があれば、さらにその前につなげる。
// mainStart は録画（pre があればその先頭）の放送時刻で、分からなければゼロ
func (m *Manager) encodeWith(ctx context.Context, req Request, dir, videoURL string, pre prefix, before *earlier, mainStart time.Time, progress func(float64)) (result, error) {
	raw, size, tsDuration, err := m.openInput(ctx, req, videoURL)
	if err != nil {
		return result{}, err
	}
	input, err := pre.withPrefix(raw)
	if err != nil {
		raw.Close()
		return result{}, err
	}
	defer input.Close()

	stats, err := m.runPipeline(ctx, dir, input, func(n int64) {
		if size > 0 {
			progress(math.Min(float64(n)/float64(size), 0.99))
		}
	})
	if err != nil {
		return result{}, err
	}
	// 録画を追いかけたときは、EPGStation が録画を終えたと言うまで読めたときだけ使う
	// （伸びなくなっただけでは、録画の途中で止まった mp4 になっているかもしれない）。長さは録画が終わってから測り直す
	if req.Follow {
		if !m.follower.RecordingFinished(ctx, req.VideoFileID) {
			return result{}, errors.New("録画が終わる前に入力が途切れました")
		}
		if tsDuration, err = epgstation.VideoDuration(ctx, videoURL); err != nil {
			return result{}, err
		}
	}

	// 確かめる: 映像と音声があり、長さが TS とほぼ同じ
	probe, err := m.probe(ctx, filepath.Join(dir, videoFile))
	if err != nil {
		return result{}, err
	}
	if !probe.video || !probe.audio {
		return result{}, permanentError{"mp4 に映像か音声がありません"}
	}
	if pre.ok() {
		// 前に足した分だけ TS より長い
		_ = os.Remove(pre.path)
		tsDuration += pre.duration
	}
	if !closeDuration(probe.duration, tsDuration) {
		return result{}, permanentError{fmt.Sprintf("mp4 の長さ（%.0f 秒）が TS（%.0f 秒）と合いません", probe.duration, tsDuration)}
	}

	// 前の受信をエンコードする。うまくいかなければ録画だけを保存する
	var earlierPieces []encodedPiece
	earlierMultiAudio := false
	if before.ok() && !mainStart.IsZero() {
		earlierPieces, earlierMultiAudio, err = m.encodeEarlier(ctx, dir, before, filepath.Join(dir, videoFile))
		if err != nil {
			if ctx.Err() != nil {
				return result{}, ctx.Err()
			}
			m.logger.Warn("録画より前に受信した TS をエンコードできないので、録画だけを保存します", "recordedId", req.RecordedID, "err", err)
			earlierPieces = nil
		}
	}

	// 副音声は、二か国語か音声が 2 つ以上あった番組だけ残す（ほかは主音声の複製）
	subAudio := req.DualMono || stats.maxAudio >= 2 || (len(earlierPieces) > 0 && earlierMultiAudio)
	if err := m.keepSubAudio(ctx, dir, subAudio, probe.duration); err != nil {
		return result{}, err
	}

	mainCaptions, err := loadCaptions(dir)
	if err != nil {
		return result{}, err
	}
	captions, duration := len(mainCaptions), probe.duration
	var gaps [][2]float64
	videoStart := mainStart
	joined := false
	if len(earlierPieces) > 0 {
		main := encodedPiece{start: mainStart, dir: dir, duration: probe.duration, captions: mainCaptions}
		n, d, g, err := m.joinEarlier(ctx, dir, earlierPieces, main, subAudio)
		switch {
		case err == nil:
			captions, duration, gaps, videoStart, joined = n, d, g, earlierPieces[0].start, true
		case ctx.Err() != nil:
			return result{}, ctx.Err()
		default:
			m.logger.Warn("録画より前に受信した TS をつなげられないので、録画だけを保存します", "recordedId", req.RecordedID, "err", err)
		}
	}
	_ = os.RemoveAll(filepath.Join(dir, earlierDir))
	if !joined {
		if err := saveCaptions(dir, mainCaptions); err != nil {
			return result{}, err
		}
	}

	if !req.DryRun {
		progress(0.995)
		if err := m.uploadWithRetry(ctx, req, filepath.Join(dir, videoFile)); err != nil {
			return result{}, uploadError{err}
		}
	}
	return result{captions: captions, subAudio: subAudio, duration: duration, videoStartAt: startMillis(videoStart), gaps: gaps}, nil
}

// keepSubAudio は副音声を残すなら長さを確かめ、残さないなら消す
func (m *Manager) keepSubAudio(ctx context.Context, dir string, keep bool, duration float64) error {
	subPath := filepath.Join(dir, SubAudioFile)
	if !keep {
		return os.Remove(subPath)
	}
	sub, err := m.probe(ctx, subPath)
	if err != nil {
		return err
	}
	if !sub.audio || !closeDuration(sub.duration, duration) {
		return permanentError{"副音声の長さが映像と合いません"}
	}
	return nil
}

// runPipeline は TS を tsreadex に通し、映像と主音声の mp4、副音声、字幕のデータを dir に書き出す。
// read には読んだバイト数の合計を渡す
func (m *Manager) runPipeline(ctx context.Context, dir string, input io.Reader, read func(int64)) (*tsStats, error) {
	stats := newTSStats()
	var total atomic.Int64
	source := io.TeeReader(input, writerFunc(func(b []byte) (int, error) {
		read(total.Add(int64(len(b))))
		return stats.Write(b)
	}))

	// どれかが失敗したら残りも止める（止めないと、読み手のいない tsreadex が書き込みで待ち続ける）
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	filter := exec.CommandContext(runCtx, m.tools.TSReadEx, tsreadex.Args...)
	filter.Stdin = source
	filtered, err := filter.StdoutPipe()
	if err != nil {
		return nil, err
	}
	settings := m.settings()
	mainCmd, mainStderr := m.ffmpeg(runCtx, mainArgs(dir, settings, m.vaapiDevice))
	subCmd, subStderr := m.ffmpeg(runCtx, subArgs(dir, settings))
	mainIn, err := mainCmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	subIn, err := subCmd.StdinPipe()
	if err != nil {
		return nil, err
	}

	var started []*exec.Cmd
	for _, c := range []*exec.Cmd{mainCmd, subCmd, filter} {
		if err := c.Start(); err != nil {
			killAndWait(started)
			return nil, fmt.Errorf("%s を起動できません: %w", filepath.Base(c.Path), err)
		}
		started = append(started, c)
	}
	// tsreadex の出力を 2 つの ffmpeg に配る。片方が止まったら書き込みが失敗して全体が止まる
	var copyErr error
	var wg sync.WaitGroup
	wg.Go(func() {
		_, copyErr = io.Copy(io.MultiWriter(mainIn, subIn), filtered)
		mainIn.Close()
		subIn.Close()
		if copyErr != nil {
			stop()
		}
	})
	// StdoutPipe は読み終えてから Wait する（先に Wait すると読んでいる途中でパイプが閉じられる）
	wg.Wait()
	filterErr := filter.Wait()
	mainErr := mainCmd.Wait()
	subErr := subCmd.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if stats.scrambledOverOnePercent() {
		return nil, permanentError{fmt.Sprintf("スクランブルが解除されていない録画です（%d / %d パケット）", stats.scrambled, stats.packets)}
	}
	// ffmpeg が先に止まったときは、その理由のほうが役に立つので先に見る
	if mainErr != nil {
		return nil, fmt.Errorf("ffmpeg（映像）が失敗しました: %w: %s", mainErr, mainStderr.LastLine())
	}
	if subErr != nil {
		return nil, fmt.Errorf("ffmpeg（副音声）が失敗しました: %w: %s", subErr, subStderr.LastLine())
	}
	if filterErr != nil {
		return nil, fmt.Errorf("tsreadex が失敗しました: %w", filterErr)
	}
	if copyErr != nil {
		return nil, fmt.Errorf("ffmpeg に渡せませんでした: %w", copyErr)
	}
	return stats, nil
}

// openInput は録画の TS を読み始める。録画中なら追いかけて読み、大きさと長さは分からないので -1 と 0 を返す
func (m *Manager) openInput(ctx context.Context, req Request, videoURL string) (io.ReadCloser, int64, float64, error) {
	if req.Follow {
		body, err := m.follower.FollowRecording(ctx, req.VideoFileID)
		return body, -1, 0, err
	}
	duration, err := epgstation.VideoDuration(ctx, videoURL)
	if err != nil {
		return nil, 0, 0, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, videoURL, nil)
	if err != nil {
		return nil, 0, 0, err
	}
	res, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("EPGStation に接続できません: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, 0, 0, fmt.Errorf("録画を読めません（%d）", res.StatusCode)
	}
	return res.Body, res.ContentLength, duration, nil
}

// killAndWait は起動したコマンドを止めて、終わるのを待つ（ゾンビやパイプを残さない）。
// 入力を待っているコマンドは止めるまで終わらないので、先に止めてから Wait する
func killAndWait(cmds []*exec.Cmd) {
	for _, c := range cmds {
		_ = c.Process.Kill()
	}
	for _, c := range cmds {
		_ = c.Wait()
	}
}

func (m *Manager) ffmpeg(ctx context.Context, args []string) (*exec.Cmd, *tailbuf.Buffer) {
	// ライブの変換や録画を邪魔しないよう、優先度を下げて動かす
	cmd := exec.CommandContext(ctx, "nice", append([]string{"-n", "19", m.tools.FFmpeg}, args...)...)
	stderr := tailbuf.New(4096)
	cmd.Stderr = stderr
	return cmd, stderr
}

// mainArgs は映像と主音声の mp4、字幕のデータの TS を書き出す。
// 2 つの出力は同じ時間軸になるので、字幕の TS の PTS がそのまま mp4 の再生位置になる
func mainArgs(dir string, s encoding.Archive, vaapiDevice string) []string {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	gpu := s.Encoder == encoding.VAAPI
	if gpu {
		// デコードとインターレース解除は CPU で行い、エンコードだけ GPU に渡す
		args = append(args, "-init_hw_device", "vaapi=va:"+vaapiDevice, "-filter_hw_device", "va")
	}
	args = append(args,
		"-fflags", "+discardcorrupt", "-analyzeduration", "10M", "-probesize", "10M",
		// 二か国語のときは主音声（左）を使う。デコーダーのオプションなので -i の前に置く
		"-dual_mono_mode", "main",
		"-f", "mpegts", "-i", "pipe:0",
		"-map", "0:v:0", "-map", "0:a:0",
	)
	// 解像度と画素の縦横比はそのまま（1440x1080 は SAR 4:3 のまま mp4 に入れる）
	var filters []string
	if s.Deinterlace != "none" {
		filters = append(filters, s.Deinterlace)
	}
	if gpu {
		filters = append(filters, "format=nv12", "hwupload")
	}
	if len(filters) > 0 {
		args = append(args, "-vf", strings.Join(filters, ","))
	}
	args = append(args, videoCodecArgs(s)...)
	return append(args,
		"-c:a", "aac", "-ac", "2", "-ar", "48000", "-b:a", strconv.Itoa(s.AudioBitrate)+"k",
		"-movflags", "+faststart",
		"-f", "mp4", filepath.Join(dir, videoFile),
		"-map", "0:d", "-c:d", "copy",
		"-muxdelay", "0", "-muxpreload", "0",
		"-f", "mpegts", filepath.Join(dir, captionsTemp),
	)
}

// videoCodecArgs は映像のエンコーダーの引数。視聴した TS から保存するときの黒い画面も、同じ引数でエンコードしてつなげる
func videoCodecArgs(s encoding.Archive) []string { return s.VideoCodecArgs() }

// subArgs は副音声だけの m4a を書き出す。二か国語のときは副音声（右）を使う。
// 第 2 音声がない番組では tsreadex が第 1 音声を複製するので、そのときは捨てる
func subArgs(dir string, s encoding.Archive) []string {
	return []string{
		"-hide_banner", "-loglevel", "error", "-nostdin",
		"-fflags", "+discardcorrupt", "-analyzeduration", "10M", "-probesize", "10M",
		"-dual_mono_mode", "sub",
		"-f", "mpegts", "-i", "pipe:0",
		"-map", "0:a:1",
		"-c:a", "aac", "-ac", "2", "-ar", "48000", "-b:a", strconv.Itoa(s.SubAudioBitrate) + "k",
		"-movflags", "+faststart",
		"-f", "mp4", filepath.Join(dir, SubAudioFile),
	}
}

// loadCaptions は ffmpeg が書き出した字幕のデータを読み、元の TS を消す
func loadCaptions(dir string) ([]Caption, error) {
	src, err := os.Open(filepath.Join(dir, captionsTemp))
	if err != nil {
		return nil, err
	}
	captions, err := readCaptions(src)
	src.Close()
	if err != nil {
		return nil, fmt.Errorf("字幕を読めません: %w", err)
	}
	_ = os.Remove(filepath.Join(dir, captionsTemp))
	return captions, nil
}

// saveCaptions は字幕を captions.json に書く
func saveCaptions(dir string, captions []Caption) error {
	dst, err := os.Create(filepath.Join(dir, CaptionsFile))
	if err != nil {
		return err
	}
	if err := writeCaptions(dst, captions); err != nil {
		dst.Close()
		return err
	}
	return dst.Close()
}

func closeDuration(a, b float64) bool {
	if b <= 0 {
		// TS の長さが分からなければ比べない
		return a > 0
	}
	return math.Abs(a-b) <= math.Max(durationToleranceSeconds, b*durationToleranceRatio)
}

type probeResult struct {
	video, audio bool
	duration     float64
}

func (m *Manager) probe(ctx context.Context, path string) (probeResult, error) {
	out, err := exec.CommandContext(ctx, m.tools.FFprobe, "-v", "error",
		"-show_entries", "format=duration:stream=codec_type", "-of", "json", path).Output()
	if err != nil {
		return probeResult{}, fmt.Errorf("%s を調べられません: %w", filepath.Base(path), err)
	}
	return parseProbe(out)
}

func parseProbe(b []byte) (probeResult, error) {
	var body struct {
		Streams []struct {
			CodecType string `json:"codec_type"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(b, &body); err != nil {
		return probeResult{}, err
	}
	var r probeResult
	for _, s := range body.Streams {
		r.video = r.video || s.CodecType == "video"
		r.audio = r.audio || s.CodecType == "audio"
	}
	r.duration, _ = strconv.ParseFloat(body.Format.Duration, 64)
	return r, nil
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }
