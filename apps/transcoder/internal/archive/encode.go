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
)

const (
	videoFile    = "video.mp4"
	captionsTemp = "captions.ts"
	// mp4 の長さが TS とこれ以上ずれたら失敗とみなす（秒と割合の大きいほう）
	durationToleranceSeconds = 10
	durationToleranceRatio   = 0.01
)

// tsreadexArgs は録画の再生（media.TSReadExArgs）と同じ。音声を 2 つにそろえ、字幕を ID3 にする
var tsreadexArgs = []string{"-x", "18/38/39", "-n", "-1", "-a", "1", "-b", "3", "-c", "5", "-u", "1", "-d", "9", "-"}

type result struct {
	captions int
	subAudio bool
	duration float64
}

// encode は TS を読みながら、mp4（映像と主音声）、副音声、字幕のデータを同時に作り、確かめてから EPGStation に登録する
func (m *Manager) encode(ctx context.Context, req Request, dir string, progress func(float64)) (result, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return result{}, err
	}
	videoURL := m.epgStationURL + "/api/videos/" + strconv.FormatInt(req.VideoFileID, 10)
	// 番組の途中から始まった録画なら、その前を視聴した分を先頭につなげる
	pre := m.preparePrefix(ctx, req, videoURL, dir)
	res, err := m.encodeWith(ctx, req, dir, videoURL, pre, progress)
	// 前に足したせいで失敗したかもしれないので、録画だけでもう一度エンコードする（録画の mp4 を失わないように）
	var upErr uploadError
	if err != nil && pre.ok() && ctx.Err() == nil && !errors.As(err, &upErr) {
		m.logger.Warn("視聴した分を前に足したエンコードが失敗したので、録画だけでやり直します", "recordedId", req.RecordedID, "err", err)
		// ffmpeg は出力があると上書きせずに止まるので、途中までの出力を消しておく
		for _, name := range []string{pre.path, filepath.Join(dir, videoFile), filepath.Join(dir, SubAudioFile), filepath.Join(dir, captionsTemp)} {
			_ = os.Remove(name)
		}
		return m.encodeWith(ctx, req, dir, videoURL, prefix{}, progress)
	}
	return res, err
}

// uploadError は EPGStation への登録の失敗（エンコードはできている）
type uploadError struct{ err error }

func (e uploadError) Error() string { return e.err.Error() }
func (e uploadError) Unwrap() error { return e.err }

// encodeWith は pre を前に足して（空なら録画だけを）エンコードする
func (m *Manager) encodeWith(ctx context.Context, req Request, dir, videoURL string, pre prefix, progress func(float64)) (result, error) {
	input, size, tsDuration, err := m.openInput(ctx, req, videoURL)
	if err != nil {
		return result{}, err
	}
	defer input.Close()

	stats := newTSStats()
	var read atomic.Int64
	source := io.TeeReader(input, writerFunc(func(b []byte) (int, error) {
		n := read.Add(int64(len(b)))
		if size > 0 {
			progress(math.Min(float64(n)/float64(size), 0.99))
		}
		return stats.Write(b)
	}))

	// どれかが失敗したら残りも止める（止めないと、読み手のいない tsreadex が書き込みで待ち続ける）
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	filter := exec.CommandContext(runCtx, m.tools.TSReadEx, tsreadexArgs...)
	filter.Stdin = source
	filtered, err := filter.StdoutPipe()
	if err != nil {
		return result{}, err
	}
	mainCmd, mainErr := m.ffmpeg(runCtx, mainArgs(dir, pre))
	subCmd, subErr := m.ffmpeg(runCtx, subArgs(dir, pre))
	mainIn, err := mainCmd.StdinPipe()
	if err != nil {
		return result{}, err
	}
	subIn, err := subCmd.StdinPipe()
	if err != nil {
		return result{}, err
	}

	for _, c := range []*exec.Cmd{mainCmd, subCmd, filter} {
		if err := c.Start(); err != nil {
			return result{}, fmt.Errorf("%s を起動できません: %w", filepath.Base(c.Path), err)
		}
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
	mainWait := mainCmd.Wait()
	subWait := subCmd.Wait()
	if ctx.Err() != nil {
		return result{}, ctx.Err()
	}
	if stats.mostlyScrambled() {
		return result{}, permanentError{fmt.Sprintf("スクランブルが解除されていない録画です（%d / %d パケット）", stats.scrambled, stats.packets)}
	}
	// ffmpeg が先に止まったときは、その理由のほうが役に立つので先に見る
	if mainWait != nil {
		return result{}, fmt.Errorf("ffmpeg（映像）が失敗しました: %w: %s", mainWait, mainErr.last())
	}
	if subWait != nil {
		return result{}, fmt.Errorf("ffmpeg（副音声）が失敗しました: %w: %s", subWait, subErr.last())
	}
	if filterErr != nil {
		return result{}, fmt.Errorf("tsreadex が失敗しました: %w", filterErr)
	}
	if copyErr != nil {
		return result{}, fmt.Errorf("ffmpeg に渡せませんでした: %w", copyErr)
	}
	// 録画を追いかけたときは、EPGStation が録画を終えたと言うまで読めたときだけ使う
	// （伸びなくなっただけでは、録画の途中で止まった mp4 になっているかもしれない）。長さは録画が終わってから測り直す
	if req.Follow {
		if !m.follower.RecordingFinished(ctx, req.VideoFileID) {
			return result{}, errors.New("録画が終わる前に入力が途切れました")
		}
		if tsDuration, err = fetchDuration(ctx, videoURL); err != nil {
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

	// 副音声は、二か国語か音声が 2 つ以上あった番組だけ残す（ほかは主音声の複製）
	subAudio := req.DualMono || stats.maxAudio >= 2
	subPath := filepath.Join(dir, SubAudioFile)
	if subAudio {
		sub, err := m.probe(ctx, subPath)
		if err != nil {
			return result{}, err
		}
		if !sub.audio || !closeDuration(sub.duration, probe.duration) {
			return result{}, permanentError{"副音声の長さが映像と合いません"}
		}
	} else if err := os.Remove(subPath); err != nil {
		return result{}, err
	}

	captions, err := convertCaptions(dir, pre.duration)
	if err != nil {
		return result{}, err
	}

	if !req.DryRun {
		progress(0.995)
		if err := m.upload(ctx, req, filepath.Join(dir, videoFile)); err != nil {
			return result{}, uploadError{err}
		}
	}
	return result{captions: captions, subAudio: subAudio, duration: probe.duration}, nil
}

// openInput は録画の TS を読み始める。録画中なら追いかけて読み、大きさと長さは分からないので -1 と 0 を返す
func (m *Manager) openInput(ctx context.Context, req Request, videoURL string) (io.ReadCloser, int64, float64, error) {
	if req.Follow {
		body, err := m.follower.FollowRecording(ctx, req.VideoFileID)
		return body, -1, 0, err
	}
	duration, err := fetchDuration(ctx, videoURL)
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

func (m *Manager) ffmpeg(ctx context.Context, args []string) (*exec.Cmd, *tailBuffer) {
	// ライブの変換や録画を邪魔しないよう、優先度を下げて動かす
	cmd := exec.CommandContext(ctx, "nice", append([]string{"-n", "19", m.tools.FFmpeg}, args...)...)
	stderr := &tailBuffer{}
	cmd.Stderr = stderr
	return cmd, stderr
}

// mainArgs は映像と主音声の mp4、字幕のデータの TS を書き出す。
// 2 つの出力は同じ時間軸になるので、字幕の TS の PTS がそのまま mp4 の再生位置になる
// （前に足す分があるときは、字幕はその長さだけずれるので convertCaptions で直す）
func mainArgs(dir string, pre prefix) []string {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	if pre.ok() {
		args = append(args, pre.input()...)
	}
	args = append(args,
		"-fflags", "+discardcorrupt", "-analyzeduration", "10M", "-probesize", "10M",
		// 二か国語のときは主音声（左）を使う。デコーダーのオプションなので -i の前に置く
		"-dual_mono_mode", "main",
		"-f", "mpegts", "-i", "pipe:0",
	)
	// 録画は入力 0（前に足す分があれば入力 1）
	in := "0"
	if pre.ok() {
		in = "1"
		args = append(args, "-filter_complex", pre.videoFilter(), "-map", "[v]", "-map", "[a]")
	} else {
		// 解像度と画素の縦横比はそのまま（1440x1080 は SAR 4:3 のまま mp4 に入れる）
		args = append(args, "-map", "0:v:0", "-map", "0:a:0", "-vf", "yadif")
	}
	return append(args,
		"-c:v", "libx264", "-preset", "medium", "-crf", "23", "-profile:v", "high", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-ac", "2", "-ar", "48000", "-b:a", "192k",
		"-movflags", "+faststart",
		"-f", "mp4", filepath.Join(dir, videoFile),
		"-map", in+":d", "-c:d", "copy",
		"-muxdelay", "0", "-muxpreload", "0",
		"-f", "mpegts", filepath.Join(dir, captionsTemp),
	)
}

// subArgs は副音声だけの m4a を書き出す。二か国語のときは副音声（右）を使う。
// 第 2 音声がない番組では tsreadex が第 1 音声を複製するので、そのときは捨てる
// 前に足す分があるときは、その音声（視聴していた音声）を前につなげて映像と長さをそろえる
func subArgs(dir string, pre prefix) []string {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	if pre.ok() {
		args = append(args, pre.input()...)
	}
	args = append(args,
		"-fflags", "+discardcorrupt", "-analyzeduration", "10M", "-probesize", "10M",
		"-dual_mono_mode", "sub",
		"-f", "mpegts", "-i", "pipe:0",
	)
	if pre.ok() {
		args = append(args, "-filter_complex", pre.subAudioFilter(), "-map", "[a]")
	} else {
		args = append(args, "-map", "0:a:1")
	}
	return append(args,
		"-c:a", "aac", "-ac", "2", "-ar", "48000", "-b:a", "128k",
		"-movflags", "+faststart",
		"-f", "mp4", filepath.Join(dir, SubAudioFile),
	)
}

// offset は前に足した長さ（秒）。字幕は録画の時間軸のままなので、その分だけ後ろにずらす
func convertCaptions(dir string, offset float64) (int, error) {
	src, err := os.Open(filepath.Join(dir, captionsTemp))
	if err != nil {
		return 0, err
	}
	defer src.Close()
	captions, err := readCaptions(src)
	if err != nil {
		return 0, fmt.Errorf("字幕を読めません: %w", err)
	}
	for i := range captions {
		captions[i].T = math.Round((captions[i].T+offset)*1000) / 1000
	}
	dst, err := os.Create(filepath.Join(dir, CaptionsFile))
	if err != nil {
		return 0, err
	}
	if err := writeCaptions(dst, captions); err != nil {
		dst.Close()
		return 0, err
	}
	if err := dst.Close(); err != nil {
		return 0, err
	}
	_ = os.Remove(filepath.Join(dir, captionsTemp))
	return len(captions), nil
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

func fetchDuration(ctx context.Context, videoURL string) (float64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, videoURL+"/duration", nil)
	if err != nil {
		return 0, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("EPGStation に接続できません: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("録画の長さを取得できません（%d）", res.StatusCode)
	}
	var body struct {
		Duration float64 `json:"duration"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return 0, fmt.Errorf("録画の長さを読めません: %w", err)
	}
	return body.Duration, nil
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }

// tailBuffer は ffmpeg のエラー出力の最後だけを残す
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if len(b.buf) > 4096 {
		b.buf = b.buf[len(b.buf)-4096:]
	}
	return len(p), nil
}

func (b *tailBuffer) last() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	lines := strings.Split(strings.TrimSpace(string(b.buf)), "\n")
	return lines[len(lines)-1]
}
