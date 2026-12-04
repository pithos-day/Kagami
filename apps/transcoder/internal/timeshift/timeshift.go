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
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	pollInterval = 500 * time.Millisecond
	// 差分のプレイリストで省いてよい範囲（最後からこれより前のセグメント）。HLS の決まりでセグメント長の 6 倍以上にする
	canSkipUntil = 60 * time.Second
)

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
// ffmpeg は -hls_list_size 0（セグメントを消さない）と program_date_time で動かす
func (st *Store) Ingest(ctx context.Context, key string, dir string) {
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
	consumed := 0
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
		entries := parsePlaylist(b)
		for ; consumed < len(entries); consumed++ {
			if err := a.add(filepath.Join(dir, entries[consumed].uri), entries[consumed]); err != nil {
				st.logger.Warn("セグメントをタイムシフトに移せません", "err", err)
			}
		}
	}
}

func (a *archive) add(src string, e entry) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	seq := a.nextSeq
	if err := os.Rename(src, filepath.Join(a.dir, segmentName(seq))); err != nil {
		return err
	}
	info, _ := os.Stat(filepath.Join(a.dir, segmentName(seq)))
	s := segment{seq: seq, start: e.start, duration: e.duration, discontinuity: a.pendingGap}
	if info != nil {
		s.size = info.Size()
	}
	// 時刻が分からなければ、前のセグメントの続きとみなす
	if s.start.IsZero() && len(a.segs) > 0 {
		s.start = a.segs[len(a.segs)-1].end()
	}
	a.segs = append(a.segs, s)
	a.nextSeq++
	a.pendingGap = false
	return nil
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

// Run は ctx が終わるまで、古いセグメントを定期的に消す
func (st *Store) Run(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			st.Prune(ctx)
		}
	}
}

// Prune は直近 keep より前のセグメントを消し、合計が上限を超えたら古いものから消す
func (st *Store) Prune(ctx context.Context) {
	st.mu.Lock()
	archives := make([]*archive, 0, len(st.archives))
	for _, a := range st.archives {
		archives = append(archives, a)
	}
	st.mu.Unlock()

	cutoff := st.now().Add(-st.keep)
	for _, a := range archives {
		a.mu.Lock()
		for len(a.segs) > 0 && !a.segs[0].end().After(cutoff) {
			a.dropFirstLocked()
		}
		a.mu.Unlock()
	}

	// 合計の上限。一番古いセグメントを持つアーカイブから消す
	for st.maxBytes > 0 {
		var total int64
		var oldest *archive
		var oldestStart time.Time
		for _, a := range archives {
			a.mu.Lock()
			for _, s := range a.segs {
				total += s.size
			}
			if len(a.segs) > 0 && (oldest == nil || a.segs[0].start.Before(oldestStart)) {
				oldest, oldestStart = a, a.segs[0].start
			}
			a.mu.Unlock()
		}
		if total <= st.maxBytes || oldest == nil {
			break
		}
		oldest.mu.Lock()
		if len(oldest.segs) > 0 {
			oldest.dropFirstLocked()
		}
		oldest.mu.Unlock()
	}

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

func (a *archive) dropFirstLocked() {
	s := a.segs[0]
	_ = os.Remove(filepath.Join(a.dir, segmentName(s.seq)))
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

// parsePlaylist は ffmpeg が書いたプレイリストのセグメント
func parsePlaylist(b []byte) []entry {
	var entries []entry
	var cur entry
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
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
	return entries
}

func parseTime(s string) time.Time {
	for _, layout := range []string{"2006-01-02T15:04:05.000-0700", "2006-01-02T15:04:05.000Z07:00", time.RFC3339Nano} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}
