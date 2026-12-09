package archive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/encoding"
	"github.com/pithos-day/kagami/apps/transcoder/internal/rawts"
)

// 終わった番組を、視聴したときに受信した TS（rawts）から保存用の mp4 にする。
//
// 受信が途切れていれば TS は何本かに分かれるので、1 本ずつ録画と同じ手順（tsreadex と ffmpeg）でエンコードし、
// 間を同じ設定でエンコードした黒い画面と無音で埋めて、つなげる（-c copy）。
// 番組の始まり・終わりの足りないところは埋めず、mp4 は最初に受信したところから最後に受信したところまでにする。
// mp4 の先頭の放送時刻は Status の VideoStartAt で返し、録画の再生はそれで実況コメントや時刻を合わせる

const (
	// これより短い途切れは、途切れとみなさない（受信の始まりの遅れや、チャンクの区切りの時刻のずれ）
	gapTolerance = 3 * time.Second
	// これより短い受信は使わない（ffmpeg が映像と音声を見分けられないことがある）。その分は黒い画面にする
	minPieceLength = 5 * time.Second
	// これより短い黒い画面は入れない
	minFillerSeconds = 0.5
)

var (
	// ErrGaps は、途切れているのに AllowGaps でないとき
	ErrGaps = errors.New("番組の途中で受信が途切れています")
	// ErrNotCovered は、番組の時間の TS が残っていないとき
	ErrNotCovered = errors.New("番組の時間に受信した TS が残っていません")
)

// RawRange は残っている TS の区間（ミリ秒）
type RawRange struct {
	StartAt int64 `json:"startAt"`
	EndAt   int64 `json:"endAt"`
}

// RawCoverage はチャンネルごとの残っている TS の区間と、残す時間
type RawCoverage struct {
	KeepMs   int64                 `json:"keepMs"`
	Channels map[string][]RawRange `json:"channels"`
}

// RawCoverage は残っている TS の区間。TS を残していなければ false
func (m *Manager) RawCoverage() (RawCoverage, bool) {
	if m.raw == nil {
		return RawCoverage{}, false
	}
	out := RawCoverage{KeepMs: m.raw.Keep().Milliseconds(), Channels: map[string][]RawRange{}}
	for id, ranges := range m.raw.Coverage() {
		rs := make([]RawRange, len(ranges))
		for i, r := range ranges {
			rs[i] = RawRange{StartAt: r.Start.UnixMilli(), EndAt: r.End.UnixMilli()}
		}
		out.Channels[strconv.FormatInt(id, 10)] = rs
	}
	return out, true
}

// checkRaw は TS から保存できるかを確かめる
func (m *Manager) checkRaw(req Request) error {
	if m.raw == nil {
		return errors.New("受信した TS を残していません（TIMESHIFT_RAW_MAX_GB）")
	}
	if req.ChannelID <= 0 || req.From <= 0 || req.To <= req.From {
		return errors.New("channelId・from・to が要ります")
	}
	covered, gaps := coverageIn(m.raw.Coverage()[req.ChannelID], time.UnixMilli(req.From), time.UnixMilli(req.To))
	switch {
	case covered < minPieceLength:
		return ErrNotCovered
	case gaps && !req.AllowGaps:
		return ErrGaps
	}
	return nil
}

// coverageIn は from〜to のうち残っている長さと、残っている部分の間に gapTolerance より長い途切れがあるか。
// 番組の始まり・終わりの足りないところは途切れとみなさない（mp4 は受信したところから受信したところまでにする）
func coverageIn(ranges []rawts.Range, from, to time.Time) (time.Duration, bool) {
	var covered time.Duration
	gaps := false
	var cursor time.Time
	for _, r := range ranges {
		start, end := maxTime(r.Start, from), minTime(r.End, to)
		if !end.After(start) {
			continue
		}
		if !cursor.IsZero() && start.Sub(cursor) > gapTolerance {
			gaps = true
		}
		covered += end.Sub(start)
		cursor = maxTime(cursor, end)
	}
	return covered, gaps
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// encodedPiece は 1 本の受信をエンコードしたもの
type encodedPiece struct {
	start    time.Time
	dir      string
	duration float64
	captions []Caption
}

func (m *Manager) encodeRaw(ctx context.Context, req Request, dir string, progress func(float64)) (result, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return result{}, err
	}
	from, to := time.UnixMilli(req.From), time.UnixMilli(req.To)
	held, err := m.raw.Hold(ctx, req.ChannelID, from, to)
	if errors.Is(err, rawts.ErrNotCovered) {
		return result{}, permanentError{ErrNotCovered.Error()}
	}
	if err != nil {
		return result{}, err
	}
	defer held.Close()

	var pieces []rawts.Piece
	for _, p := range held.Pieces {
		if p.End.Sub(p.Start) >= minPieceLength {
			pieces = append(pieces, p)
		}
	}
	if len(pieces) == 0 {
		return result{}, permanentError{ErrNotCovered.Error()}
	}

	encoded, multiAudio, err := m.encodePieces(ctx, dir, pieces, func(p float64) { progress(0.9 * p) })
	if err != nil {
		return result{}, err
	}
	subAudio := req.DualMono || multiAudio

	params, err := m.probeVideoParams(ctx, filepath.Join(encoded[0].dir, videoFile))
	if err != nil {
		return result{}, err
	}
	captions, gaps, err := m.assemble(ctx, dir, encoded, params, subAudio)
	if err != nil {
		return result{}, err
	}
	// mp4 は最初の受信の始まりから最後の受信の終わりまで
	first, last := pieces[0].Start, pieces[len(pieces)-1].End
	progress(0.95)

	probe, err := m.probe(ctx, filepath.Join(dir, videoFile))
	if err != nil {
		return result{}, err
	}
	if !probe.video || !probe.audio {
		return result{}, permanentError{"mp4 に映像か音声がありません"}
	}
	if span := last.Sub(first).Seconds(); !closeDuration(probe.duration, span) {
		return result{}, permanentError{fmt.Sprintf("mp4 の長さ（%.0f 秒）が受信した時間（%.0f 秒）と合いません", probe.duration, span)}
	}
	if subAudio {
		if err := m.keepSubAudio(ctx, dir, true, probe.duration); err != nil {
			return result{}, err
		}
	}
	if !req.DryRun {
		progress(0.995)
		if err := m.upload(ctx, req, filepath.Join(dir, videoFile)); err != nil {
			return result{}, uploadError{err}
		}
	}
	return result{captions: captions, subAudio: subAudio, duration: probe.duration, videoStartAt: first.UnixMilli(), gaps: gaps}, nil
}

// encodePieces は受信ごとの TS を dir/piece0・piece1… に録画と同じ手順でエンコードする。
// progress は全体の読んだ割合（0〜1）。副音声を残すべき（音声が 2 つ以上あった）受信があれば multiAudio は true
func (m *Manager) encodePieces(ctx context.Context, dir string, pieces []rawts.Piece, progress func(float64)) (encoded []encodedPiece, multiAudio bool, err error) {
	var total, done int64
	for _, p := range pieces {
		total += p.Size()
	}
	encoded = make([]encodedPiece, 0, len(pieces))
	for i, p := range pieces {
		pdir := filepath.Join(dir, "piece"+strconv.Itoa(i))
		if err := os.MkdirAll(pdir, 0o755); err != nil {
			return nil, false, err
		}
		input, err := p.Open()
		if err != nil {
			return nil, false, err
		}
		stats, err := m.runPipeline(ctx, pdir, input, func(n int64) {
			progress(math.Min(float64(done+n)/float64(max(total, 1)), 1))
		})
		input.Close()
		if err != nil {
			return nil, false, err
		}
		done += p.Size()
		probe, err := m.probe(ctx, filepath.Join(pdir, videoFile))
		if err != nil {
			return nil, false, err
		}
		if !probe.video || !probe.audio {
			return nil, false, permanentError{"mp4 に映像か音声がありません"}
		}
		captions, err := loadCaptions(pdir)
		if err != nil {
			return nil, false, err
		}
		multiAudio = multiAudio || stats.maxAudio >= 2
		encoded = append(encoded, encodedPiece{start: p.Start, dir: pdir, duration: probe.duration, captions: captions})
	}
	return encoded, multiAudio, nil
}

// fillerBefore は start から始まる部分の前に入れる黒い画面の長さ（秒）。from は mp4 の先頭の放送時刻。
// mp4 の先頭からの時刻と、それまでに作った長さの差にする（つなぐたびのずれがたまらないように）。短ければ 0
func fillerBefore(start, from time.Time, produced float64) float64 {
	d := start.Sub(from).Seconds() - produced
	if d < minFillerSeconds {
		return 0
	}
	return d
}

// assemble は受信ごとの mp4 と副音声の間を黒い画面と無音で埋めてつなげ、dir に video.mp4・sub.m4a・captions.json を書く。
// mp4 は最初の受信から始まる（前後は埋めない）。字幕の数と、黒い画面の区間（mp4 の先頭からの秒）を返す
func (m *Manager) assemble(ctx context.Context, dir string, pieces []encodedPiece, params videoParams, subAudio bool) (int, [][2]float64, error) {
	from := pieces[0].start
	var videos, subs []string
	var captions []Caption
	produced := 0.0
	var gaps [][2]float64
	fillers := 0
	fill := func(seconds float64) error {
		name := filepath.Join(dir, "filler"+strconv.Itoa(fillers))
		fillers++
		if err := m.run(ctx, fillerArgs(name+".mp4", params, m.settings(), m.vaapiDevice, seconds)); err != nil {
			return fmt.Errorf("黒い画面を作れません: %w", err)
		}
		probe, err := m.probe(ctx, name+".mp4")
		if err != nil {
			return err
		}
		videos = append(videos, name+".mp4")
		if subAudio {
			if err := m.run(ctx, silenceArgs(name+".m4a", m.settings(), probe.duration)); err != nil {
				return fmt.Errorf("無音を作れません: %w", err)
			}
			subs = append(subs, name+".m4a")
		}
		gaps = append(gaps, [2]float64{math.Round(produced*1000) / 1000, math.Round((produced+probe.duration)*1000) / 1000})
		produced += probe.duration
		return nil
	}
	for _, p := range pieces {
		if d := fillerBefore(p.start, from, produced); d > 0 {
			if err := fill(d); err != nil {
				return 0, nil, err
			}
		}
		for _, c := range p.captions {
			captions = append(captions, Caption{T: math.Round((c.T+produced)*1000) / 1000, D: c.D})
		}
		videos = append(videos, filepath.Join(p.dir, videoFile))
		subs = append(subs, filepath.Join(p.dir, SubAudioFile))
		produced += p.duration
	}
	if err := m.concat(ctx, dir, "video", videos, filepath.Join(dir, videoFile)); err != nil {
		return 0, nil, err
	}
	if subAudio {
		if err := m.concat(ctx, dir, "sub", subs, filepath.Join(dir, SubAudioFile)); err != nil {
			return 0, nil, err
		}
	}
	if err := saveCaptions(dir, captions); err != nil {
		return 0, nil, err
	}
	return len(captions), gaps, nil
}

// concat は files を順につなげて out に書く（エンコードし直さない）
func (m *Manager) concat(ctx context.Context, dir, name string, files []string, out string) error {
	var list strings.Builder
	for _, f := range files {
		// ファイル名は作業用のディレクトリの中で決めたものなので、' は入らない
		fmt.Fprintf(&list, "file '%s'\n", f)
	}
	listPath := filepath.Join(dir, name+".txt")
	if err := os.WriteFile(listPath, []byte(list.String()), 0o644); err != nil {
		return err
	}
	if err := m.run(ctx, []string{
		"-hide_banner", "-loglevel", "error", "-nostdin",
		"-f", "concat", "-safe", "0", "-i", listPath,
		"-map", "0", "-c", "copy", "-movflags", "+faststart", "-f", "mp4", out,
	}); err != nil {
		return fmt.Errorf("つなげられません: %w", err)
	}
	return nil
}

func (m *Manager) run(ctx context.Context, args []string) error {
	cmd, stderr := m.ffmpeg(ctx, args)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w: %s", err, stderr.LastLine())
	}
	return nil
}

// videoParams は黒い画面を受信した映像に合わせるための値
type videoParams struct {
	width, height int
	// sar は画素の縦横比（4/3 など）、fps はフレームレート（30000/1001 など）
	sar, fps string
	// 色の情報（tv・bt709 など）。分からなければ空。mp4 の情報は先頭のパーツのものになるので、黒い画面にも同じ値を付ける
	colorRange, colorSpace, colorTransfer, colorPrimaries string
}

func (m *Manager) probeVideoParams(ctx context.Context, path string) (videoParams, error) {
	out, err := exec.CommandContext(ctx, m.tools.FFprobe, "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=width,height,sample_aspect_ratio,r_frame_rate,color_range,color_space,color_transfer,color_primaries",
		"-of", "json", path).Output()
	if err != nil {
		return videoParams{}, fmt.Errorf("%s を調べられません: %w", filepath.Base(path), err)
	}
	return parseVideoParams(out)
}

func parseVideoParams(b []byte) (videoParams, error) {
	var body struct {
		Streams []struct {
			Width  int    `json:"width"`
			Height int    `json:"height"`
			SAR    string `json:"sample_aspect_ratio"`
			FPS    string `json:"r_frame_rate"`
			Range  string `json:"color_range"`
			Space  string `json:"color_space"`
			Trc    string `json:"color_transfer"`
			Prim   string `json:"color_primaries"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(b, &body); err != nil {
		return videoParams{}, err
	}
	if len(body.Streams) == 0 || body.Streams[0].Width <= 0 || body.Streams[0].Height <= 0 {
		return videoParams{}, errors.New("映像の大きさが分かりません")
	}
	s := body.Streams[0]
	known := func(v string) string {
		if v == "unknown" || v == "reserved" {
			return ""
		}
		return v
	}
	p := videoParams{
		width: s.Width, height: s.Height, sar: strings.ReplaceAll(s.SAR, ":", "/"), fps: s.FPS,
		colorRange: known(s.Range), colorSpace: known(s.Space), colorTransfer: known(s.Trc), colorPrimaries: known(s.Prim),
	}
	if p.sar == "" || strings.HasPrefix(p.sar, "0/") {
		p.sar = "1/1"
	}
	if p.fps == "" || strings.HasPrefix(p.fps, "0/") {
		p.fps = "30000/1001"
	}
	return p, nil
}

// fillerArgs は黒い画面と無音の mp4 を、受信した映像をエンコードしたときと同じ設定で作る（つなげても再生が乱れないように）
func fillerArgs(out string, p videoParams, s encoding.Archive, vaapiDevice string, seconds float64) []string {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	gpu := s.Encoder == encoding.VAAPI
	if gpu {
		args = append(args, "-init_hw_device", "vaapi=va:"+vaapiDevice, "-filter_hw_device", "va")
	}
	filters := "setsar=" + p.sar
	if gpu {
		filters += ",format=nv12,hwupload"
	}
	args = append(args,
		"-f", "lavfi", "-i", fmt.Sprintf("color=c=black:s=%dx%d:r=%s", p.width, p.height, p.fps),
		"-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo",
		"-t", strconv.FormatFloat(seconds, 'f', 3, 64),
		"-map", "0:v", "-map", "1:a", "-vf", filters,
	)
	args = append(args, videoCodecArgs(s)...)
	for _, c := range [][2]string{
		{"-color_range", p.colorRange}, {"-colorspace", p.colorSpace},
		{"-color_trc", p.colorTransfer}, {"-color_primaries", p.colorPrimaries},
	} {
		if c[1] != "" {
			args = append(args, c[0], c[1])
		}
	}
	return append(args,
		"-c:a", "aac", "-ac", "2", "-ar", "48000", "-b:a", strconv.Itoa(s.AudioBitrate)+"k",
		"-movflags", "+faststart", "-f", "mp4", out,
	)
}

// silenceArgs は副音声の途切れを埋める無音の m4a
func silenceArgs(out string, s encoding.Archive, seconds float64) []string {
	return []string{
		"-hide_banner", "-loglevel", "error", "-nostdin",
		"-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo",
		"-t", strconv.FormatFloat(seconds, 'f', 3, 64),
		"-c:a", "aac", "-ac", "2", "-ar", "48000", "-b:a", strconv.Itoa(s.SubAudioBitrate) + "k",
		"-movflags", "+faststart", "-f", "mp4", out,
	}
}
