// Package timeshift はライブの変換で作った HLS セグメントを残し、見た区間を巻き戻せるようにする。
//
// 変換（ffmpeg）が書いたセグメントをチャンネル・画質・音声ごとのアーカイブに移し、直近 keep（3 時間など）より古いものを消す。
// 変換が途切れた区間はプレイリストに EXT-X-DISCONTINUITY を入れ、各セグメントに放送時刻（PROGRAM-DATE-TIME）を付ける。
// 3 時間分のプレイリストは数千行になるので、ライブで読み直すときは古い部分を省いた差分（EXT-X-SKIP）を返せるようにする
package timeshift

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/retention"
)

const (
	// ライブの変換はプレイリストに直近の数本しか残さないので、外れる前に取り込めるよう短めにする
	pollInterval = 100 * time.Millisecond
	// 前のセグメントとこれ以内しか先へ伸びないセグメントは、重なっているとみなして捨てる。
	// 短いセグメント（ライブの最初の 0.5 秒など）は、その長さの半分まで
	overlapTolerance = 500 * time.Millisecond
	// 差分のプレイリストで省いてよい範囲（最後からこれより前のセグメント）。HLS の決まりでセグメント長の 6 倍以上にする
	canSkipUntil = 60 * time.Second
	// 縮小画像を待つセグメントの数。これより前のセグメントの画像はあきらめる（1 枚ずつ作る）
	thumbnailBacklog = 8
)

// ThumbnailPattern は、変換が一緒に書く再生バーの縮小画像のファイル名（ffmpeg の image2 の形）。
// %d は変換の先頭からの秒数で、1 秒ごとに 1 枚ある。セグメントを取り込むときに、その先頭の画像を一緒に移す
const ThumbnailPattern = "thumb%d.jpg"

func thumbnailName(n int64) string { return "thumb" + strconv.FormatInt(n, 10) + ".jpg" }

// thumbnailIndex は変換の先頭から start〜end 秒のセグメントに使う縮小画像の番号。
// セグメントの中で最初の 1 枚にし、短くて中にないときは直前の 1 枚にする
func thumbnailIndex(start, end float64) int64 {
	const eps = 1e-3
	if n := math.Ceil(start - eps); n < end-eps {
		return int64(n)
	}
	return int64(math.Floor(start + eps))
}

// pendingThumbnail はまだ書かれていない縮小画像と、それを付けるセグメント
type pendingThumbnail struct {
	seq   int64
	index int64
}

type segment struct {
	seq      int64
	start    time.Time
	duration float64
	size     int64
	// 前のセグメントとつながっていない（変換が途切れたあとの最初のセグメント）
	discontinuity bool
}

func (s segment) end() time.Time {
	return s.start.Add(time.Duration(s.duration * float64(time.Second)))
}

type archive struct {
	key string
	dir string

	mu      sync.Mutex
	segs    []segment
	nextSeq int64
	// 先頭から消した、切れ目のあるセグメントの数（EXT-X-DISCONTINUITY-SEQUENCE）
	discSeq int64
	writers int
	// 次に入るセグメントの前に切れ目を入れる
	pendingGap bool
}

type Store struct {
	root     string
	maxBytes int64
	keep     time.Duration
	logger   *slog.Logger
	now      func() time.Time

	mu       sync.Mutex
	archives map[string]*archive
}

// New は root の下にアーカイブを置き、直近 keep を残す。前回の起動で残ったものは消す
func New(root string, maxBytes int64, keep time.Duration, logger *slog.Logger) (*Store, error) {
	if err := os.RemoveAll(root); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	return &Store{root: root, maxBytes: maxBytes, keep: keep, logger: logger, now: time.Now, archives: map[string]*archive{}}, nil
}

func (st *Store) archive(key string) (*archive, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if a, ok := st.archives[key]; ok {
		return a, nil
	}
	dir := filepath.Join(st.root, strings.NewReplacer(":", "_", "/", "_").Replace(key))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	a := &archive{key: key, dir: dir}
	st.archives[key] = a
	return a, nil
}

func (st *Store) find(key string) *archive {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.archives[key]
}

// Ingest は ctx が終わるまで、dir に ffmpeg が書いたセグメントをアーカイブに移し続ける。
// ffmpeg は program_date_time で動かし、セグメントを消さない（delete_segments を付けない）。
// プレイリストは直近の数本だけでもよく、EXT-X-MEDIA-SEQUENCE から数えてまだ取り込んでいないものを移す。
// base があれば、ffmpeg の時刻（書いた時刻）の代わりに base からの長さで放送時刻を付ける
// （録画ファイルから変換するときは、実際の時間より速く書くことがあるため）
func (st *Store) Ingest(ctx context.Context, key string, dir string, base time.Time) {
	st.ingest(ctx, key, dir, base, nil)
}

// IngestAligned は Ingest と同じく取り込み、セグメントの時刻（PROGRAM-DATE-TIME）を align で直す。
// align はセグメントのファイルと ffmpeg が付けた時刻を受け取り、使う時刻を返す
func (st *Store) IngestAligned(ctx context.Context, key string, dir string, align func(path string, pdt time.Time) time.Time) {
	st.ingest(ctx, key, dir, time.Time{}, align)
}

func (st *Store) ingest(ctx context.Context, key string, dir string, base time.Time, align func(string, time.Time) time.Time) {
	a, err := st.archive(key)
	if err != nil {
		st.logger.Warn("タイムシフトの保存先を作れません", "err", err)
		return
	}
	a.mu.Lock()
	a.writers++
	a.pendingGap = len(a.segs) > 0
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.writers--
		a.mu.Unlock()
	}()

	playlist := filepath.Join(dir, "index.m3u8")
	// 次に取り込むセグメントの番号（EXT-X-MEDIA-SEQUENCE から数える）
	next := int64(0)
	// 次のセグメントの、変換の先頭からの秒数。取り込めなかったセグメントがあると分からなくなる
	offset, aligned := 0.0, true
	var thumbs []pendingThumbnail
	// これより前の縮小画像は、使ったか使わないと決まったので消してよい
	cleaned := int64(0)
	t := time.NewTicker(pollInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		b, err := os.ReadFile(playlist)
		if err != nil {
			continue
		}
		first, entries := parsePlaylist(b)
		if first > next {
			// 取り込む前にプレイリストから外れた。抜けた区間の前後はつながっていない
			st.logger.Warn("取り込む前にプレイリストから外れたセグメントがあります", "key", key, "missed", first-next)
			a.mu.Lock()
			a.pendingGap = len(a.segs) > 0
			a.mu.Unlock()
			next = first
			aligned = false
		}
		for ; next < first+int64(len(entries)); next++ {
			e := entries[next-first]
			start := offset
			offset += e.duration
			if !base.IsZero() {
				e.start = base
				base = base.Add(time.Duration(e.duration * float64(time.Second)))
			}
			if align != nil && !e.start.IsZero() {
				e.start = align(filepath.Join(dir, e.uri), e.start)
			}
			seq, added, err := a.add(filepath.Join(dir, e.uri), e)
			if err != nil {
				st.logger.Warn("セグメントをタイムシフトに移せません", "err", err)
			}
			if added && aligned {
				thumbs = append(thumbs, pendingThumbnail{seq: seq, index: thumbnailIndex(start, offset)})
			}
		}
		thumbs = a.attachThumbnails(dir, thumbs)
		// 使わない縮小画像（セグメントの間の画像や、間に合わなかった画像）を消す
		upto := int64(math.Floor(offset)) - 1
		if len(thumbs) > 0 {
			upto = min(upto, thumbs[0].index-1)
		}
		for ; cleaned <= upto; cleaned++ {
			_ = os.Remove(filepath.Join(dir, thumbnailName(cleaned)))
		}
	}
}

// attachThumbnails は書かれた縮小画像をセグメントと一緒に置き、まだ書かれていないものを返す。
// 待つのは直近 thumbnailBacklog 本まで
func (a *archive) attachThumbnails(dir string, thumbs []pendingThumbnail) []pendingThumbnail {
	rest := thumbs[:0]
	for i, t := range thumbs {
		src := filepath.Join(dir, thumbnailName(t.index))
		info, err := os.Stat(src)
		if err != nil {
			if len(thumbs)-i <= thumbnailBacklog {
				rest = append(rest, t)
			}
			continue
		}
		a.mu.Lock()
		j := t.seq - a.firstSeqLocked()
		if len(a.segs) > 0 && j >= 0 && j < int64(len(a.segs)) && a.segs[j].seq == t.seq {
			// 次のセグメントで同じ画像を使うことがあるので、移さずに写す
			if err := copyFile(src, filepath.Join(a.dir, thumbnailFile(t.seq))); err == nil {
				a.segs[j].size += info.Size()
			}
		}
		a.mu.Unlock()
	}
	return rest
}

func (a *archive) firstSeqLocked() int64 {
	if len(a.segs) == 0 {
		return a.nextSeq
	}
	return a.segs[0].seq
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}

// thumbnailFile はアーカイブに置くセグメント seq の縮小画像のファイル名
func thumbnailFile(seq int64) string { return strconv.FormatInt(seq, 10) + ".jpg" }

// ThumbnailOf は SegmentAt が返したセグメントの縮小画像。変換が一緒に書いていなければ false
func ThumbnailOf(segment string) (string, bool) {
	path := strings.TrimSuffix(segment, ".ts") + ".jpg"
	if _, err := os.Stat(path); err != nil {
		return "", false
	}
	return path, true
}

// add はセグメントをアーカイブに移し、付けた番号を返す。前と重なって捨てたときは false
func (a *archive) add(src string, e entry) (int64, bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := segment{seq: a.nextSeq, start: e.start, duration: e.duration, discontinuity: a.pendingGap}
	// セグメントは放送時刻の順に並べる（巻き戻しの位置の計算と、古いものから消すのがこの順を前提にする）。
	// 時刻が分からなければ前の続きとみなし、前と重なるなら前の終わりからにする。
	// 録画からの変換とライブの変換を切り替えたときに、同じ時間を両方が書いたら後から来た方を捨てる
	if len(a.segs) > 0 {
		last := a.segs[len(a.segs)-1].end()
		tolerance := min(overlapTolerance, time.Duration(s.duration*float64(time.Second)/2))
		if !s.start.IsZero() && !s.end().After(last.Add(tolerance)) {
			return 0, false, os.Remove(src)
		}
		if s.start.IsZero() || s.start.Before(last) {
			s.start = last
		}
	}
	if err := os.Rename(src, filepath.Join(a.dir, segmentName(s.seq))); err != nil {
		return 0, false, err
	}
	if info, err := os.Stat(filepath.Join(a.dir, segmentName(s.seq))); err == nil {
		s.size = info.Size()
	}
	a.segs = append(a.segs, s)
	a.nextSeq++
	a.pendingGap = false
	return s.seq, true, nil
}

func segmentName(seq int64) string { return strconv.FormatInt(seq, 10) + ".ts" }

// Playlist は key のアーカイブ全体のプレイリスト。ライブなので ENDLIST は付けない。
// skip なら、最後から canSkipUntil より前のセグメントを EXT-X-SKIP で省いた差分にする（hls.js が _HLS_skip で求める）
func (st *Store) Playlist(key string, skip bool) ([]byte, bool) {
	a := st.find(key)
	if a == nil {
		return nil, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.segs) == 0 {
		return nil, false
	}
	target := 1.0
	for _, s := range a.segs {
		target = math.Max(target, s.duration)
	}
	skipped := 0
	if skip {
		boundary := a.segs[len(a.segs)-1].end().Add(-canSkipUntil)
		for skipped < len(a.segs) && a.segs[skipped].end().Before(boundary) {
			skipped++
		}
	}
	var b bytes.Buffer
	// EXT-X-SKIP はバージョン 9 から
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:9\n#EXT-X-TARGETDURATION:%d\n", int(math.Ceil(target)))
	fmt.Fprintf(&b, "#EXT-X-SERVER-CONTROL:CAN-SKIP-UNTIL=%.1f\n", canSkipUntil.Seconds())
	fmt.Fprintf(&b, "#EXT-X-MEDIA-SEQUENCE:%d\n#EXT-X-DISCONTINUITY-SEQUENCE:%d\n#EXT-X-INDEPENDENT-SEGMENTS\n", a.segs[0].seq, a.discSeq)
	if skipped > 0 {
		fmt.Fprintf(&b, "#EXT-X-SKIP:SKIPPED-SEGMENTS=%d\n", skipped)
	}
	for i, s := range a.segs[skipped:] {
		if s.discontinuity {
			b.WriteString("#EXT-X-DISCONTINUITY\n")
		}
		// 時刻はつながりが切れたところと先頭にだけ付ける（あとは長さから求まる。プレイリストを小さくするため）
		if i == 0 || s.discontinuity {
			fmt.Fprintf(&b, "#EXT-X-PROGRAM-DATE-TIME:%s\n", s.start.UTC().Format("2006-01-02T15:04:05.000Z"))
		}
		fmt.Fprintf(&b, "#EXTINF:%.3f,\n%s\n", s.duration, segmentName(s.seq))
	}
	return b.Bytes(), true
}

// Keys はアーカイブの key（チャンネル・画質・音声）
func (st *Store) Keys() []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := make([]string, 0, len(st.archives))
	for k := range st.archives {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// LastEnd は key のアーカイブの最後のセグメントの終わりの放送時刻。なければ false
func (st *Store) LastEnd(key string) (time.Time, bool) {
	a := st.find(key)
	if a == nil {
		return time.Time{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.segs) == 0 {
		return time.Time{}, false
	}
	return a.segs[len(a.segs)-1].end(), true
}

// SegmentPath はセグメントのファイル。消されたか、まだないなら false
func (st *Store) SegmentPath(key, name string) (string, bool) {
	a := st.find(key)
	if a == nil {
		return "", false
	}
	seq, err := strconv.ParseInt(strings.TrimSuffix(name, ".ts"), 10, 64)
	if err != nil {
		return "", false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.segs) == 0 || seq < a.segs[0].seq || seq >= a.nextSeq {
		return "", false
	}
	return filepath.Join(a.dir, segmentName(seq)), true
}

// SegmentAt は放送時刻 at を含むセグメントのファイルと、その中の位置（秒）。見ていない時刻なら false
func (st *Store) SegmentAt(key string, at time.Time) (string, float64, bool) {
	a := st.find(key)
	if a == nil {
		return "", 0, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, s := range a.segs {
		if !at.Before(s.start) && at.Before(s.end()) {
			return filepath.Join(a.dir, segmentName(s.seq)), at.Sub(s.start).Seconds(), true
		}
	}
	return "", 0, false
}

// Run は ctx が終わるまで、古いセグメントを定期的に消す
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

// Prune は直近 keep より前のセグメントを消し、合計が上限を超えたら古いものから消す
func (st *Store) Prune() {
	st.mu.Lock()
	archives := make([]*archive, 0, len(st.archives))
	for _, a := range st.archives {
		archives = append(archives, a)
	}
	st.mu.Unlock()

	retention.Prune(archives, st.now().Add(-st.keep), st.maxBytes)

	// 書いている変換がなく、空になったアーカイブは消す
	st.mu.Lock()
	for key, a := range st.archives {
		a.mu.Lock()
		if len(a.segs) == 0 && a.writers == 0 {
			delete(st.archives, key)
			_ = os.RemoveAll(a.dir)
		}
		a.mu.Unlock()
	}
	st.mu.Unlock()
}

func (a *archive) DropEndedBy(cutoff time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for len(a.segs) > 0 && !a.segs[0].end().After(cutoff) {
		a.dropFirstLocked()
	}
}

func (a *archive) Usage() (int64, time.Time, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var size int64
	for _, s := range a.segs {
		size += s.size
	}
	if len(a.segs) == 0 {
		return size, time.Time{}, false
	}
	return size, a.segs[0].start, true
}

func (a *archive) DropOldest() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.segs) > 0 {
		a.dropFirstLocked()
	}
}

func (a *archive) dropFirstLocked() {
	s := a.segs[0]
	_ = os.Remove(filepath.Join(a.dir, segmentName(s.seq)))
	_ = os.Remove(filepath.Join(a.dir, thumbnailFile(s.seq)))
	a.segs = a.segs[1:]
	if s.discontinuity {
		a.discSeq++
	}
	// 先頭になったセグメントの前の切れ目は、もう意味がないので消す（数え方は discSeq に移す）
	if len(a.segs) > 0 && a.segs[0].discontinuity {
		a.segs[0].discontinuity = false
		a.discSeq++
	}
}

type entry struct {
	uri      string
	duration float64
	start    time.Time
}

// parsePlaylist は ffmpeg が書いたプレイリストの先頭のセグメントの番号（EXT-X-MEDIA-SEQUENCE）と、セグメント
func parsePlaylist(b []byte) (int64, []entry) {
	var first int64
	var entries []entry
	var cur entry
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(line, "#EXT-X-MEDIA-SEQUENCE:"):
			first, _ = strconv.ParseInt(strings.TrimPrefix(line, "#EXT-X-MEDIA-SEQUENCE:"), 10, 64)
		case strings.HasPrefix(line, "#EXT-X-PROGRAM-DATE-TIME:"):
			cur.start = parseTime(strings.TrimPrefix(line, "#EXT-X-PROGRAM-DATE-TIME:"))
		case strings.HasPrefix(line, "#EXTINF:"):
			v, _, _ := strings.Cut(strings.TrimPrefix(line, "#EXTINF:"), ",")
			cur.duration, _ = strconv.ParseFloat(v, 64)
		case line == "" || strings.HasPrefix(line, "#"):
		default:
			cur.uri = line
			entries = append(entries, cur)
			cur = entry{}
		}
	}
	return first, entries
}

func parseTime(s string) time.Time {
	for _, layout := range []string{"2006-01-02T15:04:05.000-0700", "2006-01-02T15:04:05.000Z07:00", time.RFC3339Nano} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}
