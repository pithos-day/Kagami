package rawts

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/mpegts"
)

// 終わった番組を、視聴したときに受信した TS から保存する。
// 残っている区間を返し（Coverage）、保存するときは番組の時間のチャンクを別の場所にハードリンクして、
// エンコードの途中で古いものから消されないようにする（Hold）

// Range は残っている TS の区間
type Range struct {
	Start time.Time
	End   time.Time
}

// これより短い切れ目は、つながっているとみなす（チャンクの区切りの時刻のずれ）
const joinGap = time.Second

// Keep は TS を残す時間
func (st *Store) Keep() time.Duration { return st.keep }

// Coverage はチャンネルごとの残っている区間。書いているチャンクは、いままでを入れる
func (st *Store) Coverage() map[int64][]Range {
	st.mu.Lock()
	channels := make(map[int64]*channel, len(st.channels))
	for id, c := range st.channels {
		channels[id] = c
	}
	st.mu.Unlock()
	now := st.now()
	out := map[int64][]Range{}
	for id, c := range channels {
		c.mu.Lock()
		var ranges []Range
		add := func(start, end time.Time) {
			if n := len(ranges); n > 0 && start.Sub(ranges[n-1].End) < joinGap {
				ranges[n-1].End = maxTime(ranges[n-1].End, end)
				return
			}
			ranges = append(ranges, Range{start, end})
		}
		for _, k := range c.chunks {
			add(k.start, k.end)
		}
		if !c.openStart.IsZero() {
			add(c.openStart, now)
		}
		c.mu.Unlock()
		if len(ranges) > 0 {
			out[id] = ranges
		}
	}
	return out
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// Piece は Hold で切り出した、1 回の受信の続き。順に読めば 1 本の TS になる
type Piece struct {
	// Start・End は切り出した部分の放送時刻（チャンクの中の割合から見積もる）
	Start time.Time
	End   time.Time
	files []pieceFile
}

type pieceFile struct {
	path string
	// skip は先頭から飛ばすバイト数、limit は読むバイト数（0 なら終わりまで）
	skip, limit int64
}

// Size は読むバイト数
func (p Piece) Size() int64 {
	var n int64
	for _, f := range p.files {
		if f.limit > 0 {
			n += f.limit
		} else if info, err := os.Stat(f.path); err == nil {
			n += info.Size() - f.skip
		}
	}
	return n
}

// Open は切り出した TS を先頭から読む
func (p Piece) Open() (io.ReadCloser, error) {
	readers := make([]io.Reader, 0, len(p.files))
	closers := make([]io.Closer, 0, len(p.files))
	closeAll := func() {
		for _, c := range closers {
			_ = c.Close()
		}
	}
	for _, pf := range p.files {
		f, err := os.Open(pf.path)
		if err != nil {
			closeAll()
			return nil, err
		}
		closers = append(closers, f)
		if _, err := f.Seek(pf.skip, io.SeekStart); err != nil {
			closeAll()
			return nil, err
		}
		var r io.Reader = f
		if pf.limit > 0 {
			r = io.LimitReader(f, pf.limit)
		}
		readers = append(readers, r)
	}
	return multiCloser{Reader: io.MultiReader(readers...), closers: closers}, nil
}

type multiCloser struct {
	io.Reader
	closers []io.Closer
}

func (m multiCloser) Close() error {
	var first error
	for _, c := range m.closers {
		if err := c.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// Held は Hold で確保したチャンク。使い終わったら Close で消す
type Held struct {
	dir    string
	Pieces []Piece
}

func (h *Held) Close() error { return os.RemoveAll(h.dir) }

// holdWait は、番組の終わりを含むチャンクがまだ書いている途中のとき、一覧に載るまで待つ長さ
const holdWait = 2 * chunkLength

var holdSeq atomic.Int64

// Hold は channelID の from〜to のチャンクをハードリンクで確保し、受信ごとに切り出す。
// 番組の始まりと終わりを含むチャンクは、チャンクの中の割合から見積もった位置（パケットの境目）で切る
func (st *Store) Hold(ctx context.Context, channelID int64, from, to time.Time) (*Held, error) {
	c := st.channel(channelID)
	if c == nil {
		return nil, ErrNotCovered
	}
	// 終わりを含むチャンクを書いている途中なら、区切られるまで少し待つ
	deadline := st.now().Add(holdWait)
	for {
		c.mu.Lock()
		waiting := !c.openStart.IsZero() && c.openStart.Before(to)
		c.mu.Unlock()
		if !waiting || !st.now().Before(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}

	dir := filepath.Join(st.root, "hold", strconv.FormatInt(holdSeq.Add(1), 10))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	held := &Held{dir: dir}
	// リンクは c.mu を持ったまま作る（その間に Prune が消さないように）。録画の書き込みも c.mu を取るので、コピーはしない
	c.mu.Lock()
	var chunks []chunk
	var linkErr error
	for _, k := range c.chunks {
		if !k.end.After(from) || !k.start.Before(to) {
			continue
		}
		if err := os.Link(c.path(k.seq), filepath.Join(dir, strconv.FormatInt(k.seq, 10)+".ts")); err != nil {
			linkErr = err
			break
		}
		chunks = append(chunks, k)
	}
	c.mu.Unlock()
	if linkErr != nil {
		_ = held.Close()
		return nil, linkErr
	}
	if len(chunks) == 0 {
		_ = held.Close()
		return nil, ErrNotCovered
	}
	held.Pieces = cutPieces(chunks, from, to, func(seq int64) string {
		return filepath.Join(dir, strconv.FormatInt(seq, 10)+".ts")
	})
	return held, nil
}

// ErrNotCovered は、その時間の TS が残っていないとき
var ErrNotCovered = errors.New("その時間に受信した TS が残っていません")

// cutPieces は from〜to にかかるチャンクを、受信（run）が変わるところと、時刻の切れ目で分ける
func cutPieces(chunks []chunk, from, to time.Time, path func(int64) string) []Piece {
	var pieces []Piece
	for i, k := range chunks {
		pf := pieceFile{path: path(k.seq)}
		start, end := k.start, k.end
		if k.start.Before(from) {
			pf.skip = packetOffset(k, from)
			start = from
		}
		if k.end.After(to) {
			pf.limit = packetOffset(k, to) - pf.skip
			end = to
		}
		if pf.limit < 0 || (pf.limit == 0 && k.end.After(to)) || pf.skip >= k.size {
			continue
		}
		n := len(pieces)
		if n > 0 && i > 0 && chunks[i-1].run == k.run && k.start.Sub(pieces[n-1].End) < joinGap {
			pieces[n-1].files = append(pieces[n-1].files, pf)
			pieces[n-1].End = end
			continue
		}
		pieces = append(pieces, Piece{Start: start, End: end, files: []pieceFile{pf}})
	}
	return pieces
}

// packetOffset はチャンクの中で at に当たる位置（パケットの境目）。時刻から割合で見積もる
func packetOffset(k chunk, at time.Time) int64 {
	span := k.end.Sub(k.start)
	if span <= 0 {
		return 0
	}
	off := int64(float64(k.size) * float64(at.Sub(k.start)) / float64(span))
	off = max(0, min(off, k.size))
	return off - off%mpegts.PacketSize
}
