// Package rawts はライブ視聴で Mirakurun から受け取った TS を、変換せずにそのまま残す。
//
// 番組の途中で予約して録画が始まったとき、その前を視聴していた分を録画の前につなげて、
// 録画と同じ条件で 1 回だけエンコードするのに使う（副音声・字幕もそのまま残る）。
// チャンネルごとに数秒ずつのファイル（チャンク）に分けて書き、直近 keep より古いものと、合計の上限を超えた古いものを消す。
// 1 回の受信（変換の開始から終わりまで）を run と呼び、同じ run のチャンクはつなげれば 1 本の TS になる
package rawts

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/mpegts"
	"github.com/pithos-day/kagami/apps/transcoder/internal/retention"
)

const (
	// chunkLength ごとに新しいファイルにする（切り出す位置の細かさ）
	chunkLength = 5 * time.Second
)

type chunk struct {
	seq   int64
	run   int64
	start time.Time
	end   time.Time
	size  int64
}

type channel struct {
	dir string

	mu      sync.Mutex
	chunks  []chunk
	nextSeq int64
	nextRun int64
	writing bool
	// 書いているチャンクの始まり（書いていなければゼロ）。残っている区間に、まだ一覧に載せていないチャンクも入れるのに使う
	openStart time.Time
}

type Store struct {
	root     string
	maxBytes int64
	keep     time.Duration
	logger   *slog.Logger
	now      func() time.Time

	mu       sync.Mutex
	channels map[int64]*channel
}

// New は root の下に TS を置き、直近 keep を残す。前回の起動で残ったものは消す
func New(root string, maxBytes int64, keep time.Duration, logger *slog.Logger) (*Store, error) {
	if err := os.RemoveAll(root); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	return &Store{root: root, maxBytes: maxBytes, keep: keep, logger: logger, now: time.Now, channels: map[int64]*channel{}}, nil
}

func (st *Store) channel(id int64) *channel {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.channels[id]
}

func (c *channel) path(seq int64) string {
	return filepath.Join(c.dir, strconv.FormatInt(seq, 10)+".ts")
}

// Writer は channelID の TS を書き始める。同じチャンネルをほかの変換がもう書いていれば false（同じ放送なので 1 本でよい）
func (st *Store) Writer(channelID int64) (io.WriteCloser, bool) {
	// st.mu を持ったまま c.mu を取る。間で Prune が空のチャンネルを消すと、map にないチャンネルに書いてしまう
	st.mu.Lock()
	c := st.channels[channelID]
	if c == nil {
		c = &channel{dir: filepath.Join(st.root, strconv.FormatInt(channelID, 10))}
		st.channels[channelID] = c
	}
	c.mu.Lock()
	st.mu.Unlock()
	defer c.mu.Unlock()
	if c.writing {
		return nil, false
	}
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		st.logger.Warn("TS の保存先を作れません", "err", err)
		return nil, false
	}
	c.writing = true
	run := c.nextRun
	c.nextRun++
	return &writer{st: st, c: c, run: run}, true
}

// Tee は channelID の TS を受け取るたびに書く書き先。ほかの変換が同じチャンネルを書いていれば書かず、
// それが終わったら引き継ぐ（画質の切り替えや、先に見ていた人が離れたときも残し続ける）。
// 渡す TS は先頭がパケットの境目であること（Mirakurun のストリームはそうなっている）
func (st *Store) Tee(channelID int64) io.WriteCloser {
	return &tee{st: st, id: channelID}
}

type tee struct {
	st      *Store
	id      int64
	w       io.WriteCloser
	total   int64 // これまでに受け取ったバイト数（途中から書くときにパケットの境目を求める）
	skip    int64 // 書き始めるまでに飛ばすバイト数
	nextTry time.Time
}

func (t *tee) Write(p []byte) (int, error) {
	n := len(p)
	if t.w == nil {
		if now := t.st.now(); !now.Before(t.nextTry) {
			if w, ok := t.st.Writer(t.id); ok {
				t.w = w
				t.skip = (mpegts.PacketSize - t.total%mpegts.PacketSize) % mpegts.PacketSize
			} else {
				t.nextTry = now.Add(time.Second)
			}
		}
	}
	t.total += int64(n)
	if t.w == nil {
		return n, nil
	}
	if t.skip > 0 {
		k := min(t.skip, int64(len(p)))
		p = p[k:]
		t.skip -= k
	}
	if len(p) > 0 {
		_, _ = t.w.Write(p)
	}
	return n, nil
}

func (t *tee) Close() error {
	if t.w != nil {
		return t.w.Close()
	}
	return nil
}

// writer はチャンクに分けて書く。チャンクはパケットの境目で切る
type writer struct {
	st  *Store
	c   *channel
	run int64

	f       *os.File
	cur     chunk
	synced  bool
	written int64 // run の先頭からのバイト数（パケットの境目を求める）
	failed  bool
}

func (w *writer) Write(p []byte) (int, error) {
	n := len(p)
	if w.failed {
		return n, nil
	}
	// 最初の同期バイトから書く（run の先頭をパケットの境目にする）
	if !w.synced {
		i := bytes.IndexByte(p, mpegts.SyncByte)
		if i < 0 {
			return n, nil
		}
		p = p[i:]
		w.synced = true
	}
	for len(p) > 0 {
		now := w.st.now()
		if w.f == nil {
			if err := w.open(now); err != nil {
				w.fail(err)
				return n, nil
			}
		}
		// 区切りの時刻を過ぎたら、パケットの境目まで書いて次のチャンクにする
		take := len(p)
		if now.Sub(w.cur.start) >= chunkLength {
			rest := int((mpegts.PacketSize - w.written%mpegts.PacketSize) % mpegts.PacketSize)
			if rest == 0 {
				w.rotate(now)
				continue
			}
			take = min(take, rest)
		}
		m, err := w.f.Write(p[:take])
		w.written += int64(m)
		w.cur.size += int64(m)
		if err != nil {
			w.fail(err)
			return n, nil
		}
		p = p[take:]
	}
	return n, nil
}

func (w *writer) open(now time.Time) error {
	w.c.mu.Lock()
	seq := w.c.nextSeq
	w.c.nextSeq++
	w.c.mu.Unlock()
	f, err := os.Create(w.c.path(seq))
	if err != nil {
		return err
	}
	w.f = f
	w.cur = chunk{seq: seq, run: w.run, start: now}
	w.c.mu.Lock()
	w.c.openStart = now
	w.c.mu.Unlock()
	return nil
}

// rotate は書いているチャンクを閉じて一覧に載せる
func (w *writer) rotate(now time.Time) {
	if w.f == nil {
		return
	}
	_ = w.f.Close()
	w.f = nil
	w.cur.end = now
	w.c.mu.Lock()
	defer w.c.mu.Unlock()
	w.c.openStart = time.Time{}
	if w.cur.size == 0 {
		_ = os.Remove(w.c.path(w.cur.seq))
		return
	}
	w.c.chunks = append(w.c.chunks, w.cur)
}

// fail は書けなくなったら、視聴を止めないように書くのだけやめる
func (w *writer) fail(err error) {
	w.st.logger.Warn("受信した TS を残せません", "err", err)
	w.failed = true
	if w.f != nil {
		_ = w.f.Close()
		_ = os.Remove(w.c.path(w.cur.seq))
		w.f = nil
		w.c.mu.Lock()
		w.c.openStart = time.Time{}
		w.c.mu.Unlock()
	}
}

func (w *writer) Close() error {
	w.rotate(w.st.now())
	w.c.mu.Lock()
	w.c.writing = false
	w.c.mu.Unlock()
	return nil
}

// Run は ctx が終わるまで、古いチャンクを定期的に消す
func (st *Store) Run(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			st.Prune()
		}
	}
}

// Prune は直近 keep より前のチャンクを消し、合計が上限を超えたら古いものから消す。
// 書いている変換がなく、空になったチャンネルは消す
func (st *Store) Prune() {
	st.mu.Lock()
	channels := make([]*channel, 0, len(st.channels))
	for _, c := range st.channels {
		channels = append(channels, c)
	}
	st.mu.Unlock()

	retention.Prune(channels, st.now().Add(-st.keep), st.maxBytes)

	// Writer と同じく st.mu → c.mu の順に取る
	st.mu.Lock()
	for id, c := range st.channels {
		c.mu.Lock()
		if len(c.chunks) == 0 && !c.writing {
			delete(st.channels, id)
			_ = os.RemoveAll(c.dir)
		}
		c.mu.Unlock()
	}
	st.mu.Unlock()
}

func (c *channel) DropEndedBy(cutoff time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for len(c.chunks) > 0 && !c.chunks[0].end.After(cutoff) {
		c.dropFirstLocked()
	}
}

func (c *channel) Usage() (int64, time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var size int64
	for _, k := range c.chunks {
		size += k.size
	}
	if len(c.chunks) == 0 {
		return size, time.Time{}, false
	}
	return size, c.chunks[0].start, true
}

func (c *channel) DropOldest() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.chunks) > 0 {
		c.dropFirstLocked()
	}
}

func (c *channel) dropFirstLocked() {
	_ = os.Remove(c.path(c.chunks[0].seq))
	c.chunks = c.chunks[1:]
}

// Prefix は録画の前につなげる TS の切り出しの結果
type Prefix struct {
	// Start は切り出した TS の先頭の放送時刻（チャンクの単位なので数秒ずれる）
	Start time.Time
	// Duration は切り出した長さの見積もり
	Duration time.Duration
	// Bytes は書いたバイト数
	Bytes int64
}

// ErrNoOverlap は、残した TS の中に録画の先頭が見つからなかったとき（受信が録画の開始より前に途切れていたなど）
var ErrNoOverlap = errors.New("残した TS に録画の先頭が見つかりません")

// WritePrefix は channelID の残した TS から、from 以降で、録画の先頭（head）の映像のパケットの直前までを w に書く。
// 録画が始まった後も同じ放送を受信し続けていれば、録画の先頭と同じパケットが残っているので、そこで切れば継ぎ目なくつながる。
// near は録画の先頭のおおよその放送時刻で、その前後 searchWindow を探す
func (st *Store) WritePrefix(channelID int64, from, near time.Time, head [][]byte, w io.Writer) (Prefix, error) {
	if len(head) == 0 {
		return Prefix{}, errors.New("録画の先頭のパケットがありません")
	}
	c := st.channel(channelID)
	if c == nil {
		return Prefix{}, ErrNoOverlap
	}
	c.mu.Lock()
	chunks := append([]chunk(nil), c.chunks...)
	c.mu.Unlock()

	runChunks, search, ok := selectRun(chunks, from, near)
	if !ok {
		return Prefix{}, ErrNoOverlap
	}

	pos, ok, err := findHead(c, runChunks, search, head)
	if err != nil {
		return Prefix{}, err
	}
	if !ok {
		return Prefix{}, ErrNoOverlap
	}
	n, err := copyUntil(c, runChunks, pos, w)
	if err != nil {
		return Prefix{}, err
	}
	k := runChunks[pos.chunk]
	// 見つけた位置の放送時刻は、チャンクの中の割合から見積もる
	at := k.start
	if k.size > 0 {
		at = at.Add(time.Duration(float64(k.end.Sub(k.start)) * float64(pos.offset) / float64(k.size)))
	}
	return Prefix{Start: runChunks[0].start, Duration: at.Sub(runChunks[0].start), Bytes: n}, nil
}

// selectRun は near を含む受信（run）のチャンクのうち、from を含むチャンクから near+searchWindow までを返す。
// search は録画の先頭を探し始める位置（near-searchWindow にかかるチャンク）。使えるチャンクがなければ ok は false
func selectRun(chunks []chunk, from, near time.Time) (runChunks []chunk, search int, ok bool) {
	// near を含むチャンクの run を使う（なければ前後 searchWindow にかかる最初のチャンク）
	idx := -1
	for i, k := range chunks {
		if !k.start.After(near) && k.end.After(near) {
			idx = i
			break
		}
		if idx < 0 && !k.start.After(near.Add(searchWindow)) && k.end.After(near.Add(-searchWindow)) {
			idx = i
		}
	}
	if idx < 0 {
		return nil, 0, false
	}
	run := chunks[idx].run
	// 同じ run のチャンクは続いて並んでいる（1 チャンネルを書くのは一度に 1 つ）
	first, last := idx, idx
	for first > 0 && chunks[first-1].run == run {
		first--
	}
	for last+1 < len(chunks) && chunks[last+1].run == run && !chunks[last+1].start.After(near.Add(searchWindow)) {
		last++
	}
	// 書き出すのは from を含むチャンクから
	for first < last && !chunks[first].end.After(from) {
		first++
	}
	runChunks = chunks[first : last+1]
	// 探すのは near の前 searchWindow から
	search = 0
	for search < len(runChunks)-1 && !runChunks[search].end.After(near.Add(-searchWindow)) {
		search++
	}
	return runChunks, search, true
}

// searchWindow は録画の先頭を探す、見積もった時刻の前後の幅
const searchWindow = 90 * time.Second

type position struct {
	chunk  int
	offset int64
}

// matchLength は録画の先頭と比べるパケットの数
const matchLength = 200

// minMatchLength は照合に要る最小のパケットの数。録画の先頭の映像のパケットがこれより少なければ、並びが短すぎるので探さない
const minMatchLength = 20

// headSequence は録画の先頭で一番多い PID（映像）のパケットを、先頭から matchLength 個まで取り出す。
// 予約の録画（番組ごとのストリーム）は PSI を先に出してから途中の位置の映像・音声を流すので、
// 全部の PID の並びでは比べられない。映像の PID だけなら、視聴のストリームと同じ並びになる
func headSequence(head [][]byte) (int, [][]byte) {
	count := map[int]int{}
	best := -1
	for _, p := range head {
		id := mpegts.PID(p)
		count[id]++
		if best < 0 || count[id] > count[best] {
			best = id
		}
	}
	var seq [][]byte
	for _, p := range head {
		if mpegts.PID(p) == best {
			seq = append(seq, p)
			if len(seq) == matchLength {
				break
			}
		}
	}
	return best, seq
}

// findHead は chunks[from:] から、録画の先頭の映像のパケットと同じ並びを探し、その最初のパケットの位置を返す。
// そこで切って録画をつなげると、映像・音声とも続きになる
func findHead(c *channel, chunks []chunk, from int, head [][]byte) (position, bool, error) {
	pid, seq := headSequence(head)
	if len(seq) < minMatchLength {
		return position{}, false, nil
	}
	type packet struct {
		pos  position
		data []byte
	}
	window := make([]packet, 0, len(seq)+1)
	matched := func() bool {
		if len(window) < len(seq) {
			return false
		}
		for i := range seq {
			if !bytes.Equal(window[i].data, seq[i]) {
				return false
			}
		}
		return true
	}
	buf := make([]byte, mpegts.PacketSize)
	for ci := from; ci < len(chunks); ci++ {
		f, err := os.Open(c.path(chunks[ci].seq))
		if err != nil {
			return position{}, false, err
		}
		r := bufio.NewReaderSize(f, 1<<20)
		var off int64
		for {
			if _, err := io.ReadFull(r, buf); err != nil {
				// 終わりまで読んだら次のチャンクへ。読めないときは見つからなかったことにせず、原因を返す
				if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
					break
				}
				f.Close()
				return position{}, false, err
			}
			if buf[0] == mpegts.SyncByte && mpegts.PID(buf) == pid {
				window = append(window, packet{pos: position{ci, off}, data: append([]byte(nil), buf...)})
				if len(window) > len(seq) {
					window = window[1:]
				}
				if matched() {
					f.Close()
					return window[0].pos, true, nil
				}
			}
			off += mpegts.PacketSize
		}
		f.Close()
	}
	return position{}, false, nil
}

// copyUntil は chunks の先頭から pos の直前までを w に書く
func copyUntil(c *channel, chunks []chunk, pos position, w io.Writer) (int64, error) {
	var total int64
	for ci := 0; ci <= pos.chunk; ci++ {
		f, err := os.Open(c.path(chunks[ci].seq))
		if err != nil {
			return total, err
		}
		var r io.Reader = f
		if ci == pos.chunk {
			r = io.LimitReader(f, pos.offset)
		}
		n, err := io.Copy(w, r)
		f.Close()
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// HeadPackets は TS の先頭から n 個のパケットを取り出す（録画の先頭を探す目印）
func HeadPackets(r io.Reader, n int) ([][]byte, error) {
	br := bufio.NewReader(r)
	// 先頭が同期していなければ同期バイトまで飛ばす
	for {
		b, err := br.ReadByte()
		if err != nil {
			return nil, err
		}
		if b == mpegts.SyncByte {
			_ = br.UnreadByte()
			break
		}
	}
	out := make([][]byte, 0, n)
	for len(out) < n {
		buf := make([]byte, mpegts.PacketSize)
		if _, err := io.ReadFull(br, buf); err != nil {
			return out, err
		}
		if buf[0] == mpegts.SyncByte {
			out = append(out, buf)
		}
	}
	return out, nil
}
