// Package storyboard は、録画の全体から小さい画像を一定の間隔で取り出して何枚かのスプライト画像にまとめる。
// 再生バーにカーソルを合わせたときは、1 枚ずつ ffmpeg で作るのではなく、ここで作った画像から切り出して出す。
// 1 本につき 1 回だけ録画ファイルを最後まで読む（キーフレームだけをデコードする）
package storyboard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"
)

const (
	// 1 マスの大きさ（16:9）。再生バーの上には 176px で出す
	CellWidth  = 192
	CellHeight = 108
	// 1 枚のスプライト画像に並べる数（1920x1080 になる）
	Columns = 10
	Rows    = 10
	// 録画の全体をこの数くらいに区切る（短くても 2 秒おき）
	targetCells = 300
	minStep     = 2
	// 長さの見積もりがずれても作りすぎないための上限
	maxCells = targetCells * 2
	// 1 本を作る時間の上限（1 時間の TS で 1 分ほど）
	buildTimeout = 15 * time.Minute
	// 作れなかった録画は、しばらくやり直さない
	retryAfter   = 10 * time.Minute
	jpegQuality  = 70
	manifestName = "manifest.json"
)

// Manifest は作ったスプライト画像の並び。画像は Sheets 枚で、0.jpg から順に Count マスを左上から横に並べる
type Manifest struct {
	// 1 マスが表す秒数。position 秒のマスは floor(position / Step)
	Step    int `json:"step"`
	Count   int `json:"count"`
	Sheets  int `json:"sheets"`
	Columns int `json:"columns"`
	Rows    int `json:"rows"`
	Width   int `json:"width"`
	Height  int `json:"height"`
}

// State はスプライト画像の状態
type State string

const (
	Ready State = "ready"
	// 作っている途中か、作るのを待っている
	Pending State = "pending"
	// 録画中や、作れなかったなどで、いまは出せない（1 枚ずつの画像を使う）
	Unavailable State = "unavailable"
)

// Source は録画ファイルを読むためのもの
type Source interface {
	// Duration は録画の長さ（秒）
	Duration(ctx context.Context, videoFileID int64) (float64, error)
	// Finished は録画が終わっているか。録画中のファイルは伸びていくので作らない
	Finished(ctx context.Context, videoFileID int64) bool
	// Frames は step 秒おきの画像を CellWidth x CellHeight の RGBA で順に書き出す
	Frames(ctx context.Context, videoFileID int64, step int) (io.ReadCloser, error)
}

// Store は作ったスプライト画像を dir の下に録画ごとに置く。作るのは 1 本ずつ
type Store struct {
	dir    string
	keep   int
	src    Source
	logger *slog.Logger

	mu     sync.Mutex
	queue  []int64
	queued map[int64]bool
	failed map[int64]time.Time
	wake   chan struct{}
	now    func() time.Time
}

// New は dir に置く Store を作る。keep 本を超えたら古いものから消す
func New(dir string, keep int, src Source, logger *slog.Logger) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	// 途中で止まったときの作りかけを消す
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".tmp" {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
	return &Store{
		dir: dir, keep: keep, src: src, logger: logger,
		queued: map[int64]bool{}, failed: map[int64]time.Time{},
		wake: make(chan struct{}, 1), now: time.Now,
	}, nil
}

// Get は videoFileID のスプライト画像の並びを返す。まだなければ作り始める
func (s *Store) Get(ctx context.Context, videoFileID int64) (State, *Manifest) {
	if m, err := s.read(videoFileID); err == nil {
		return Ready, m
	}
	s.mu.Lock()
	queued := s.queued[videoFileID]
	failedAt, failed := s.failed[videoFileID]
	s.mu.Unlock()
	if queued {
		return Pending, nil
	}
	if failed && s.now().Sub(failedAt) < retryAfter {
		return Unavailable, nil
	}
	if !s.src.Finished(ctx, videoFileID) {
		return Unavailable, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.queued[videoFileID] {
		s.queued[videoFileID] = true
		s.queue = append(s.queue, videoFileID)
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
	return Pending, nil
}

// Sheet は videoFileID の n 枚目のスプライト画像のパス
func (s *Store) Sheet(videoFileID int64, n int) (string, bool) {
	m, err := s.read(videoFileID)
	if err != nil || n < 0 || n >= m.Sheets {
		return "", false
	}
	return filepath.Join(s.path(videoFileID), strconv.Itoa(n)+".jpg"), true
}

// Run は頼まれた録画のスプライト画像を 1 本ずつ作る。ctx が終わるまで戻らない
func (s *Store) Run(ctx context.Context) {
	for {
		s.mu.Lock()
		var id int64
		ok := len(s.queue) > 0
		if ok {
			id = s.queue[0]
		}
		s.mu.Unlock()
		if !ok {
			select {
			case <-ctx.Done():
				return
			case <-s.wake:
				continue
			}
		}

		started := s.now()
		m, err := s.build(ctx, id)
		s.mu.Lock()
		s.queue = s.queue[1:]
		delete(s.queued, id)
		if err != nil {
			s.failed[id] = s.now()
		}
		s.mu.Unlock()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			s.logger.Warn("再生バーのスプライト画像を作れません", "videoFileId", id, "err", err)
			continue
		}
		s.logger.Info("再生バーのスプライト画像を作りました", "videoFileId", id, "count", m.Count,
			"took", s.now().Sub(started).Round(time.Millisecond))
		s.prune()
	}
}

func (s *Store) path(videoFileID int64) string {
	return filepath.Join(s.dir, strconv.FormatInt(videoFileID, 10))
}

// Ready は作り終えたスプライト画像の並び。まだなければ作り始めずに false を返す
func (s *Store) Ready(videoFileID int64) (*Manifest, bool) {
	m, err := s.read(videoFileID)
	return m, err == nil
}

func (s *Store) read(videoFileID int64) (*Manifest, error) {
	b, err := os.ReadFile(filepath.Join(s.path(videoFileID), manifestName))
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *Store) build(ctx context.Context, videoFileID int64) (*Manifest, error) {
	ctx, cancel := context.WithTimeout(ctx, buildTimeout)
	defer cancel()
	duration, err := s.src.Duration(ctx, videoFileID)
	if err != nil {
		return nil, err
	}
	if duration <= 0 {
		return nil, errors.New("録画の長さが分かりません")
	}
	step := StepFor(duration)
	frames, err := s.src.Frames(ctx, videoFileID, step)
	if err != nil {
		return nil, err
	}
	defer frames.Close()

	final := s.path(videoFileID)
	tmp := final + ".tmp"
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return nil, err
	}
	m, err := writeSheets(frames, tmp, step)
	// ffmpeg が途中で失敗したときは、読めたところまでで作らない
	if cerr := frames.Close(); err == nil && cerr != nil {
		err = cerr
	}
	if err == nil {
		err = checkCount(m.Count, duration, step)
	}
	if err == nil {
		err = writeManifest(tmp, m)
	}
	if err == nil {
		_ = os.RemoveAll(final)
		err = os.Rename(tmp, final)
	}
	if err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}
	return m, nil
}

// checkCount は取り出せた数が録画の長さに見合うか確かめる。途中で読めなくなったときや、
// 時刻が飛んで同じ画像が並んだときのスプライト画像を残すと、ずれた画像を出し続けるので作らない
func checkCount(count int, duration float64, step int) error {
	expected := duration / float64(step)
	switch {
	case count == 0:
		return errors.New("画像を 1 枚も取り出せません")
	case count >= maxCells:
		return fmt.Errorf("画像が多すぎます（%d 枚、%.0f 枚のはず）", count, expected)
	case float64(count) < expected*0.9:
		return fmt.Errorf("画像が足りません（%d 枚、%.0f 枚のはず）", count, expected)
	}
	return nil
}

// StepFor は長さ duration 秒の録画で、1 マスが表す秒数
func StepFor(duration float64) int {
	return max(minStep, int(math.Round(duration/targetCells)))
}

// writeSheets は r から 1 マスずつ読み、Columns x Rows ごとに dir/0.jpg, 1.jpg… に書く
func writeSheets(r io.Reader, dir string, step int) (*Manifest, error) {
	frameSize := CellWidth * CellHeight * 4
	frame := make([]byte, frameSize)
	perSheet := Columns * Rows
	var sheet *image.RGBA
	m := &Manifest{Step: step, Columns: Columns, Rows: Rows, Width: CellWidth, Height: CellHeight}
	flush := func() error {
		if sheet == nil {
			return nil
		}
		if err := writeJPEG(filepath.Join(dir, strconv.Itoa(m.Sheets)+".jpg"), sheet); err != nil {
			return err
		}
		m.Sheets++
		sheet = nil
		return nil
	}
	for m.Count < maxCells {
		if _, err := io.ReadFull(r, frame); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				break
			}
			return nil, err
		}
		i := m.Count % perSheet
		if sheet == nil {
			// 最後の 1 枚は使う行までにして小さくする
			sheet = image.NewRGBA(image.Rect(0, 0, Columns*CellWidth, Rows*CellHeight))
		}
		x, y := i%Columns*CellWidth, i/Columns*CellHeight
		for row := range CellHeight {
			dst := sheet.PixOffset(x, y+row)
			copy(sheet.Pix[dst:dst+CellWidth*4], frame[row*CellWidth*4:(row+1)*CellWidth*4])
		}
		m.Count++
		if i == perSheet-1 {
			if err := flush(); err != nil {
				return nil, err
			}
		}
	}
	if sheet != nil {
		used := (m.Count%perSheet + Columns - 1) / Columns
		sheet = sheet.SubImage(image.Rect(0, 0, Columns*CellWidth, used*CellHeight)).(*image.RGBA)
	}
	if err := flush(); err != nil {
		return nil, err
	}
	return m, nil
}

func writeJPEG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: jpegQuality}); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func writeManifest(dir string, m *Manifest) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, manifestName), b, 0o644)
}

// prune は keep 本を超えた分を、作った日時の古いものから消す
func (s *Store) prune() {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	type built struct {
		name string
		at   time.Time
	}
	var all []built
	for _, e := range entries {
		if !e.IsDir() || filepath.Ext(e.Name()) == ".tmp" {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		all = append(all, built{e.Name(), info.ModTime()})
	}
	if len(all) <= s.keep {
		return
	}
	slices.SortFunc(all, func(a, b built) int { return a.at.Compare(b.at) })
	for _, b := range all[:len(all)-s.keep] {
		if err := os.RemoveAll(filepath.Join(s.dir, b.name)); err != nil {
			s.logger.Warn("古いスプライト画像を消せません", "name", b.name, "err", err)
		}
	}
}

// FrameArgs は input（-i まで）から step 秒おきの画像を RGBA で標準出力に書く ffmpeg の引数
func FrameArgs(input []string, step int) []string {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-fflags", "+discardcorrupt",
		// キーフレームだけをデコードする（間のフレームは使わないので、全部デコードするより何倍も速い）
		"-skip_frame", "nokey"}
	args = append(args, input...)
	return append(args,
		"-map", "0:v:0", "-an", "-sn", "-dn",
		"-vf", fmt.Sprintf("fps=1/%d,scale=%d:%d,setsar=1", step, CellWidth, CellHeight),
		"-f", "rawvideo", "-pix_fmt", "rgba", "pipe:1",
	)
}
