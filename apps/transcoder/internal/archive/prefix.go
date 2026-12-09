package archive

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/epgstation"
	"github.com/pithos-day/kagami/apps/transcoder/internal/mpegts"
	"github.com/pithos-day/kagami/apps/transcoder/internal/rawts"
)

// 番組の途中で予約して録画が始まったとき、その番組を視聴していて受信した TS（rawts）が残っていれば、
// 録画の前の部分としてそれを録画の TS の前につなげ、1 本の TS として保存用の mp4 にエンコードする。
// 録画と同じ放送をそのまま受信したものなので、映像・音声・副音声・字幕とも録画と同じ条件になる。EPGStation の TS には手を付けない
const (
	// 番組の開始からこれ以上遅れて始まった録画だけ、前を足す（普通の録画も数秒は遅れて始まる）
	prefixLateStart = 30 * time.Second
	// これより短ければ足さない
	prefixMinLength = 5 * time.Second
	prefixFile      = "prefix.ts"
	// 録画の先頭から読むパケットの数（映像の並びを比べる目印）
	headPackets = 3000
)

// RawTS は視聴したときに受信した TS（rawts.Store）
type RawTS interface {
	WritePrefix(channelID int64, from, near time.Time, head [][]byte, w io.Writer) (rawts.Prefix, error)
	Coverage() map[int64][]rawts.Range
	Keep() time.Duration
	Hold(ctx context.Context, channelID int64, from, to time.Time) (*rawts.Held, error)
}

// SetRawTS は、途中から始まった録画の前に視聴したときに受信した TS を足したり、
// 終わった番組をその TS から保存したりできるようにする
func (m *Manager) SetRawTS(r RawTS) { m.raw = r }

// prefix は録画の前につなげる TS。path が空なら足さない
type prefix struct {
	path string
	// 足す長さ（秒、見積もり）。mp4 の長さを確かめるときに足す
	duration float64
	// start は足す TS の先頭（つなげた mp4 の先頭）の放送時刻
	start time.Time
	// recordingStart は録画の先頭の放送時刻（視聴した TS の中で録画の先頭が見つかった位置）
	recordingStart time.Time
}

func (p prefix) ok() bool { return p.path != "" }

// recordingStart は録画中のファイルの先頭の放送時刻を、いまの時刻と録画の長さから見積もる。
// 番組の開始から prefixLateStart 以内なら、番組の開始時刻にする（普通の録画も数秒は遅れて始まる）。
// 録画を追いかけるジョブでなければ、または長さが分からなければゼロ
func (m *Manager) recordingStart(ctx context.Context, req Request, videoURL string) time.Time {
	if !req.Follow || req.ProgramStartAt <= 0 {
		return time.Time{}
	}
	duration, err := epgstation.VideoDuration(ctx, videoURL)
	if err != nil {
		m.logger.Info("録画の長さが分からないので、録画の先頭の時刻は見積もりません", "recordedId", req.RecordedID, "err", err)
		return time.Time{}
	}
	fileStart := m.now().Add(-time.Duration(duration * float64(time.Second)))
	programStart := time.UnixMilli(req.ProgramStartAt)
	if fileStart.Sub(programStart) < prefixLateStart {
		return programStart
	}
	return fileStart
}

// preparePrefix は録画中のファイルが番組の途中から始まっていれば（fileStart は recordingStart の見積もり）、
// 番組の開始から録画の先頭の直前までに受信した TS を dir に書き出す。
// 足せないとき（視聴していない、録画の開始まで受信が続いていない、調べられない）は空を返し、いつもどおり録画だけをエンコードする
func (m *Manager) preparePrefix(ctx context.Context, req Request, videoURL, dir string, fileStart time.Time) prefix {
	if m.raw == nil || fileStart.IsZero() || req.ChannelID <= 0 {
		return prefix{}
	}
	log := m.logger.With("recordedId", req.RecordedID)
	programStart := time.UnixMilli(req.ProgramStartAt)
	if fileStart.Sub(programStart) < prefixLateStart {
		return prefix{}
	}
	head, err := readHead(ctx, videoURL)
	if err != nil {
		log.Info("録画の先頭を読めないので、前の部分は足しません", "err", err)
		return prefix{}
	}
	path := filepath.Join(dir, prefixFile)
	f, err := os.Create(path)
	if err != nil {
		log.Warn("視聴した分を書き出せないので、前の部分は足しません", "err", err)
		return prefix{}
	}
	pre, err := m.writePrefix(ctx, req.ChannelID, programStart, fileStart, head, f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(path)
		log.Info("番組の途中から録画が始まりましたが、その前を視聴した分は足せません", "fileStart", fileStart, "err", err)
		return prefix{}
	}
	if pre.Duration < prefixMinLength {
		_ = os.Remove(path)
		log.Info("視聴した分が短いので、前の部分は足しません", "seconds", pre.Duration.Seconds())
		return prefix{}
	}
	log.Info("番組の途中から始まった録画の前に、視聴した分を足します", "from", pre.Start, "seconds", pre.Duration.Seconds(), "bytes", pre.Bytes)
	return prefix{path: path, duration: pre.Duration.Seconds(), start: pre.Start, recordingStart: pre.Start.Add(pre.Duration)}
}

// 受信した TS は数秒ごとのファイルに区切ってから探せるようになるので、録画が始まった直後は見つからないことがある。
// そのときは区切られるまで待って探し直す
const prefixRetry = 12 * time.Second

func (m *Manager) writePrefix(ctx context.Context, channelID int64, from, near time.Time, head [][]byte, f *os.File) (rawts.Prefix, error) {
	deadline := m.now().Add(prefixRetry)
	for {
		pre, err := m.raw.WritePrefix(channelID, from, near, head, f)
		if !errors.Is(err, rawts.ErrNoOverlap) || !m.now().Before(deadline) {
			return pre, err
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return pre, err
		}
		if err := f.Truncate(0); err != nil {
			return pre, err
		}
		select {
		case <-ctx.Done():
			return pre, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// readHead は録画の TS の先頭のパケットを読む
func readHead(ctx context.Context, videoURL string) ([][]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, videoURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", (headPackets+1)*mpegts.PacketSize))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusPartialContent {
		return nil, fmt.Errorf("録画を読めません（%d）", res.StatusCode)
	}
	return rawts.HeadPackets(io.LimitReader(res.Body, (headPackets+1)*mpegts.PacketSize), headPackets)
}

// withPrefix は録画の入力の前に、足す TS をつなげる。2 つで 1 本の TS になる
func (p prefix) withPrefix(input io.ReadCloser) (io.ReadCloser, error) {
	if !p.ok() {
		return input, nil
	}
	f, err := os.Open(p.path)
	if err != nil {
		return nil, err
	}
	return prefixedInput{Reader: io.MultiReader(f, input), closers: []io.Closer{f, input}}, nil
}

type prefixedInput struct {
	io.Reader
	closers []io.Closer
}

func (p prefixedInput) Close() error {
	var first error
	for _, c := range p.closers {
		if err := c.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}
