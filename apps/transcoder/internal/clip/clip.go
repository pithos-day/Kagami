// Package clip は、ライブで見た区間か録画から 5〜60 秒を切り出して、クリップの mp4 と縮小画像を作る。
//
// ライブは巻き戻し用に残したセグメント（timeshift）から作る。画面のエディタも同じセグメントで見て範囲を選ぶので、
// 選んだ場面と同じところから切り出せる（セグメントには放送時刻が付いている）。
// 録画は EPGStation のファイル（TS か mp4）の位置で切り出す。
// どちらも保存用の mp4 と同じ設定でエンコードし直し、選んだ位置ちょうどから始める（キーフレームに合わせない）。
//
// できたファイルは server が取りに来て保存し、終わったら消す。作業場所は timeshift と同じファイルシステムに置く
// （セグメントをハードリンクで確保するため）
package clip

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/encoding"
	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
	"github.com/pithos-day/kagami/apps/transcoder/internal/tailbuf"
	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
	"github.com/pithos-day/kagami/apps/transcoder/internal/tsreadex"
)

const (
	// クリップの長さ（秒）。画面と server でも同じ範囲に制限する
	MinSeconds = 5
	MaxSeconds = 60
	// 長さの比べ方の誤差（画面は 0.1 秒単位で選ぶ）
	lengthTolerance = 0.05
	// 録画の TS はバイト位置の見積もりで読み始めるので、この秒数だけ手前から読む（seekTolerance は 1 秒）
	recordedLeadSeconds = 3
	// 区間の端がセグメントの外にずれていてよい長さ（セグメントの時刻の丸め）
	edgeTolerance = 500 * time.Millisecond
	// できた mp4 の長さが、選んだ長さとこれ以上ずれていたら失敗にする
	durationTolerance = 1.0
	// 同時に作るクリップの数（ライブの変換と録画のエンコードを邪魔しないように）
	concurrency = 1
	// 1 本を作るのにかける時間の上限
	timeout = 5 * time.Minute
	// 縮小画像の大きさ（16:9）
	thumbnailSize = "640:360"
)

// 取り出してよいファイル。パスの外を読ませないよう、名前を固定する
const (
	VideoFile     = "clip.mp4"
	ThumbnailFile = "thumb.jpg"
)

var (
	// ErrGap は、区間の途中で受信が途切れているとき
	ErrGap = errors.New("選んだ範囲の途中で受信が途切れています")
	// ErrNotCovered は、区間の映像が残っていないとき
	ErrNotCovered = errors.New("選んだ範囲の映像が残っていません")
)

var idPattern = regexp.MustCompile(`^[0-9a-f]{8,64}$`)

// Source はクリップの元
const (
	SourceLive     = "live"
	SourceRecorded = "recorded"
)

// Request は 1 本のクリップの依頼
type Request struct {
	Source string `json:"source"`
	// ライブ（Source が live）のチャンネル・画質・音声と、放送時刻の From〜To（Unix ミリ秒）
	ChannelID int64       `json:"channelId,omitempty"`
	Quality   string      `json:"quality,omitempty"`
	Audio     media.Audio `json:"audio,omitempty"`
	From      int64       `json:"from,omitempty"`
	To        int64       `json:"to,omitempty"`
	// 録画（Source が recorded）のファイルと、ファイルの先頭からの Start〜End（秒）。TS なら IsTS
	VideoFileID int64   `json:"videoFileId,omitempty"`
	IsTS        bool    `json:"isTs,omitempty"`
	Start       float64 `json:"start,omitempty"`
	End         float64 `json:"end,omitempty"`
}

// Seconds はクリップの長さ（秒）
func (r Request) Seconds() float64 {
	if r.Source == SourceLive {
		return float64(r.To-r.From) / 1000
	}
	return r.End - r.Start
}

// Validate は依頼の形と長さを確かめる
func (r Request) Validate() error {
	switch r.Source {
	case SourceLive:
		src := media.Source{Kind: media.Live, ChannelID: r.ChannelID, Audio: r.Audio}
		if err := src.Validate(); err != nil {
			return err
		}
		if r.Quality == "" || r.From <= 0 {
			return errors.New("quality と from が要ります")
		}
	case SourceRecorded:
		if r.VideoFileID <= 0 || r.Start < 0 || math.IsNaN(r.Start) || math.IsNaN(r.End) {
			return errors.New("videoFileId と start が要ります")
		}
	default:
		return fmt.Errorf("source は live か recorded です: %q", r.Source)
	}
	if s := r.Seconds(); s < MinSeconds-lengthTolerance || s > MaxSeconds+lengthTolerance {
		return fmt.Errorf("クリップの長さは %d〜%d 秒にしてください", MinSeconds, MaxSeconds)
	}
	return nil
}

// Result はできたクリップ
type Result struct {
	// Duration は mp4 の長さ（秒）、Size は mp4 の大きさ（バイト）
	Duration float64 `json:"duration"`
	Size     int64   `json:"size"`
}

// Recorded は録画のファイルを読む（media.Runtime）
type Recorded interface {
	OpenRecordedAt(ctx context.Context, videoFileID int64, position float64) (io.ReadCloser, float64, error)
}

// Segments はライブで見た区間のセグメント（timeshift.Store）
type Segments interface {
	Hold(key string, from, to time.Time, dir string) ([]timeshift.HeldSegment, error)
}

type Tools struct {
	FFmpeg   string
	FFprobe  string
	TSReadEx string
}

type Manager struct {
	dir           string
	tools         Tools
	epgStationURL string
	segments      Segments
	recorded      Recorded
	encoding      encoding.Archive
	vaapiDevice   string
	logger        *slog.Logger
	sem           chan struct{}
}

// New は作業場所 dir を空にして Manager を作る
func New(dir string, tools Tools, epgStationURL string, segments Segments, recorded Recorded,
	settings encoding.Archive, vaapiDevice string, logger *slog.Logger) (*Manager, error) {
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if settings.Encoder == "" {
		settings = encoding.Defaults().Archive
	}
	return &Manager{
		dir: dir, tools: tools, epgStationURL: epgStationURL, segments: segments, recorded: recorded,
		encoding: settings, vaapiDevice: vaapiDevice, logger: logger, sem: make(chan struct{}, concurrency),
	}, nil
}

func (m *Manager) jobDir(id string) string { return filepath.Join(m.dir, id) }

// Make は id のクリップを作る。終わるまで待ち、できたファイルは File で取り出す
func (m *Manager) Make(ctx context.Context, id string, req Request) (Result, error) {
	if !idPattern.MatchString(id) {
		return Result{}, errors.New("id が正しくありません")
	}
	if err := req.Validate(); err != nil {
		return Result{}, err
	}
	select {
	case m.sem <- struct{}{}:
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
	defer func() { <-m.sem }()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	dir := m.jobDir(id)
	if err := os.RemoveAll(dir); err != nil {
		return Result{}, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Result{}, err
	}
	result, err := m.make(ctx, dir, req)
	if err != nil {
		_ = os.RemoveAll(dir)
		return Result{}, err
	}
	m.logger.Info("クリップを作りました", "id", id, "source", req.Source, "duration", result.Duration, "size", result.Size)
	return result, nil
}

func (m *Manager) make(ctx context.Context, dir string, req Request) (Result, error) {
	out := filepath.Join(dir, VideoFile)
	var err error
	switch req.Source {
	case SourceLive:
		err = m.fromLive(ctx, dir, req, out)
	default:
		err = m.fromRecorded(ctx, req, out)
	}
	if err != nil {
		return Result{}, err
	}
	duration, err := m.duration(ctx, out)
	if err != nil {
		return Result{}, err
	}
	if math.Abs(duration-req.Seconds()) > durationTolerance {
		return Result{}, fmt.Errorf("mp4 の長さ（%.1f 秒）が選んだ長さ（%.1f 秒）と合いません", duration, req.Seconds())
	}
	if err := m.run(ctx, nil, thumbnailArgs(out, filepath.Join(dir, ThumbnailFile), duration)); err != nil {
		return Result{}, fmt.Errorf("縮小画像を作れません: %w", err)
	}
	info, err := os.Stat(out)
	if err != nil {
		return Result{}, err
	}
	return Result{Duration: duration, Size: info.Size()}, nil
}

// fromLive は巻き戻し用のセグメントを確保して、つなげた TS から切り出す
func (m *Manager) fromLive(ctx context.Context, dir string, req Request, out string) error {
	if m.segments == nil {
		return ErrNotCovered
	}
	key, _ := media.Source{Kind: media.Live, ChannelID: req.ChannelID, Audio: req.Audio}.ShareKey(req.Quality)
	from, to := time.UnixMilli(req.From), time.UnixMilli(req.To)
	segDir := filepath.Join(dir, "segments")
	held, err := m.segments.Hold(key, from, to, segDir)
	if errors.Is(err, timeshift.ErrNotCovered) {
		return ErrNotCovered
	}
	if err != nil {
		return err
	}
	defer os.RemoveAll(segDir)
	offset, err := liveOffset(held, from, to)
	if err != nil {
		return err
	}
	files := make([]io.Reader, 0, len(held))
	for _, s := range held {
		f, err := os.Open(s.Path)
		if err != nil {
			return err
		}
		defer f.Close()
		files = append(files, f)
	}
	// セグメントは 1 本の変換の続きなので、TS のままつなげれば 1 本の TS になる。
	// すでにインターレースを解除した映像なので、解除しない
	args := encodeArgs([]string{"-f", "mpegts", "-i", "pipe:0"}, offset, req.Seconds(), false, m.encoding, m.vaapiDevice, out)
	return m.run(ctx, io.MultiReader(files...), args)
}

// liveOffset は確保したセグメントが from〜to を途切れずに含むかを確かめ、先頭のセグメントから from までの秒数を返す
func liveOffset(held []timeshift.HeldSegment, from, to time.Time) (float64, error) {
	if len(held) == 0 {
		return 0, ErrNotCovered
	}
	first, last := held[0], held[len(held)-1]
	if first.Start.After(from.Add(edgeTolerance)) || last.End().Before(to.Add(-edgeTolerance)) {
		return 0, ErrNotCovered
	}
	for _, s := range held[1:] {
		if s.Discontinuity {
			return 0, ErrGap
		}
	}
	return math.Max(0, from.Sub(first.Start).Seconds()), nil
}

// fromRecorded は録画のファイルから切り出す。mp4 は ffmpeg が Range で位置まで飛び、
// TS は再生と同じくバイト位置の見積もりから読み始めて、実際の開始位置との差を切り捨てる
func (m *Manager) fromRecorded(ctx context.Context, req Request, out string) error {
	if !req.IsTS {
		url := m.epgStationURL + "/api/videos/" + strconv.FormatInt(req.VideoFileID, 10)
		input := []string{"-ss", formatSeconds(req.Start), "-i", url}
		return m.run(ctx, nil, encodeArgs(input, 0, req.Seconds(), true, m.encoding, m.vaapiDevice, out))
	}
	if m.recorded == nil {
		return ErrNotCovered
	}
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	body, start, err := m.recorded.OpenRecordedAt(runCtx, req.VideoFileID, math.Max(0, req.Start-recordedLeadSeconds))
	if err != nil {
		return err
	}
	defer body.Close()
	// 放送の TS は番組の切り替わりで音声の構成が変わることがあるので、録画のエンコードと同じく tsreadex で整える
	filter := exec.CommandContext(runCtx, m.tools.TSReadEx, tsreadex.Args...)
	filter.Stdin = body
	filtered, err := filter.StdoutPipe()
	if err != nil {
		return err
	}
	if err := filter.Start(); err != nil {
		return fmt.Errorf("tsreadex を起動できません: %w", err)
	}
	offset := math.Max(0, req.Start-start)
	args := encodeArgs([]string{"-f", "mpegts", "-i", "pipe:0"}, offset, req.Seconds(), true, m.encoding, m.vaapiDevice, out)
	err = m.run(runCtx, filtered, args)
	// ffmpeg は切り出し終えたら読むのをやめるので、tsreadex は書き込みに失敗して止まる。その失敗は見ない
	stop()
	_ = filter.Wait()
	return err
}

// encodeArgs は input（-i まで）の seek 秒から seconds 秒を、保存用の mp4 と同じ設定でエンコードする引数。
// seek は入力のあとに置いて、デコードしてから捨てる（キーフレームに合わせずに、その位置ちょうどから始める）
func encodeArgs(input []string, seek, seconds float64, deinterlace bool, s encoding.Archive, vaapiDevice, out string) []string {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	gpu := s.Encoder == encoding.VAAPI
	if gpu {
		args = append(args, "-init_hw_device", "vaapi=va:"+vaapiDevice, "-filter_hw_device", "va")
	}
	args = append(args,
		"-fflags", "+discardcorrupt", "-analyzeduration", "10M", "-probesize", "10M",
		// 二か国語のときは主音声（左）を使う
		"-dual_mono_mode", "main",
	)
	args = append(args, input...)
	if seek > 0 {
		args = append(args, "-ss", formatSeconds(seek))
	}
	args = append(args, "-t", formatSeconds(seconds), "-map", "0:v:0", "-map", "0:a:0")
	var filters []string
	if deinterlace && s.Deinterlace != "none" {
		filters = append(filters, s.Deinterlace)
	}
	if gpu {
		filters = append(filters, "format=nv12", "hwupload")
	}
	if len(filters) > 0 {
		args = append(args, "-vf", strings.Join(filters, ","))
	}
	args = append(args, s.VideoCodecArgs()...)
	return append(args,
		"-c:a", "aac", "-ac", "2", "-ar", "48000", "-b:a", strconv.Itoa(s.AudioBitrate)+"k",
		"-movflags", "+faststart", "-f", "mp4", "-y", out,
	)
}

// thumbnailArgs は mp4 の 1 秒目（短ければ真ん中）を 16:9 の JPEG にする
func thumbnailArgs(video, out string, duration float64) []string {
	return []string{
		"-hide_banner", "-loglevel", "error", "-nostdin",
		"-ss", formatSeconds(math.Min(1, duration/2)), "-i", video,
		"-frames:v", "1", "-vf", "scale=" + thumbnailSize + ",setsar=1",
		"-q:v", "4", "-f", "image2", "-y", out,
	}
}

func formatSeconds(s float64) string { return strconv.FormatFloat(math.Max(s, 0), 'f', 3, 64) }

func (m *Manager) run(ctx context.Context, stdin io.Reader, args []string) error {
	// ライブの変換や録画を邪魔しないよう、優先度を下げて動かす
	cmd := exec.CommandContext(ctx, "nice", append([]string{"-n", "19", m.tools.FFmpeg}, args...)...)
	cmd.Stdin = stdin
	stderr := tailbuf.New(4096)
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("ffmpeg が失敗しました: %w: %s", err, stderr.LastLine())
	}
	return nil
}

func (m *Manager) duration(ctx context.Context, path string) (float64, error) {
	out, err := exec.CommandContext(ctx, m.tools.FFprobe, "-v", "error",
		"-show_entries", "format=duration", "-of", "json", path).Output()
	if err != nil {
		return 0, fmt.Errorf("mp4 を調べられません: %w", err)
	}
	var body struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &body); err != nil {
		return 0, err
	}
	d, err := strconv.ParseFloat(body.Format.Duration, 64)
	if err != nil || d <= 0 {
		return 0, errors.New("mp4 の長さが分かりません")
	}
	return d, nil
}

// File はできたクリップのファイル。なければ false
func (m *Manager) File(id, name string) (string, bool) {
	if !idPattern.MatchString(id) || (name != VideoFile && name != ThumbnailFile) {
		return "", false
	}
	path := filepath.Join(m.jobDir(id), name)
	if _, err := os.Stat(path); err != nil {
		return "", false
	}
	return path, true
}

// Delete は取り出し終えたクリップの作業場所を消す
func (m *Manager) Delete(id string) error {
	if !idPattern.MatchString(id) {
		return errors.New("id が正しくありません")
	}
	return os.RemoveAll(m.jobDir(id))
}
