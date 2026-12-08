package cmsignal

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
)

// ライブは、巻き戻し用に残したセグメント（timeshift）を解析する。見た区間だけが対象になる。
// セグメントを chunkSegments 本ずつのまとまりに分けて解析し、まとまりごとに覚えておく
// （巻き戻せる 3 時間を何度も解析し直さない）。まとまりの切れ目をまたぐ無音を取りこぼさないよう、
// 前のセグメントを 1 本足して解析し、重なった無音はつなげる。
// ライブの映像はセグメントごと（2 秒）にしかキーフレームがないので、すべてのコマをデコードする

const (
	// まとまりのセグメントの数（2 秒のセグメントで 1 分）
	chunkSegments = 30
	// 1 つのまとまりを解析する時間の上限
	chunkTimeout = 2 * time.Minute
	// 解析できなかったまとまりは、しばらくやり直さない
	chunkRetryAfter = time.Minute
	// これより古いまとまりは忘れる（巻き戻せる 3 時間より少し長く）
	liveKeep = 3*time.Hour + 15*time.Minute
	// いま受信しているまとまりは、解析したあとにこの本数のセグメントが増えたら解析し直す（2 秒のセグメントで 20 秒）
	edgeRegrow = 10
	// 前のセグメントとこれより離れていたら、つながっていないとみなす（timeshift の windowGap と同じ）
	liveGap = 1500 * time.Millisecond
)

// Window は巻き戻し用のセグメント（timeshift.Store）
type Window interface {
	Window(key string, from, to time.Time) []timeshift.Segment
	SegmentPath(key, name string) (string, bool)
}

// LiveSignals はライブの手がかり。時刻は放送時刻（Unix ミリ秒）
type LiveSignals struct {
	Silences [][2]int64 `json:"silences"`
	Cuts     []int64    `json:"cuts"`
	// Covered は解析を終えた区間
	Covered [][2]int64 `json:"covered"`
	// Pending はまだ解析していない区間がある
	Pending bool `json:"pending"`
}

type chunkResult struct {
	count    int
	from, to int64
	silences [][2]int64
	cuts     []int64
	failedAt time.Time
}

type chunkJob struct {
	key   string
	first int64
	count int
	segs  []timeshift.Segment
}

// Live はライブのセグメントの手がかりを、まとまりごとに解析して覚えておく
type Live struct {
	win    Window
	run    Runner
	gate   *Gate
	logger *slog.Logger
	now    func() time.Time

	mu      sync.Mutex
	results map[string]map[int64]*chunkResult
	queued  map[string]bool
	queue   []chunkJob
	wake    chan struct{}
}

func NewLive(win Window, run Runner, gate *Gate, logger *slog.Logger) *Live {
	return &Live{win: win, run: run, gate: gate, logger: logger, now: time.Now,
		results: map[string]map[int64]*chunkResult{}, queued: map[string]bool{}, wake: make(chan struct{}, 1)}
}

func segmentSeq(name string) (int64, bool) {
	n, err := strconv.ParseInt(strings.TrimSuffix(name, ".ts"), 10, 64)
	return n, err == nil
}

// chunks は segs をまとまりに分ける。まとまりは同じ番号の区切りの中で、つながっているセグメント
func chunks(segs []timeshift.Segment) [][]timeshift.Segment {
	var out [][]timeshift.Segment
	var prevSeq int64 = -1
	var prevEnd time.Time
	for _, s := range segs {
		seq, ok := segmentSeq(s.Name)
		if !ok {
			continue
		}
		joined := len(out) > 0 && seq == prevSeq+1 && seq/chunkSegments == prevSeq/chunkSegments &&
			!s.Discontinuity && s.Start.Sub(prevEnd) <= liveGap
		if joined {
			out[len(out)-1] = append(out[len(out)-1], s)
		} else {
			out = append(out, []timeshift.Segment{s})
		}
		prevSeq, prevEnd = seq, s.End()
	}
	return out
}

// Get は key のアーカイブの from〜to の手がかり。解析していないまとまりがあれば、解析を頼んで Pending にする
func (l *Live) Get(key string, from, to time.Time) LiveSignals {
	// まとまりの前のセグメントも要るので、少し前から取る
	segs := l.win.Window(key, from.Add(-10*time.Second), to)
	groups := chunks(segs)
	out := LiveSignals{Silences: [][2]int64{}, Cuts: []int64{}, Covered: [][2]int64{}}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneLocked()
	results := l.results[key]
	queuedJob := false
	for i, g := range groups {
		if g[len(g)-1].End().Before(from) {
			continue
		}
		first, _ := segmentSeq(g[0].Name)
		last := first + int64(len(g))
		r, rFirst := findResult(results, first)
		ok := r != nil && r.failedAt.IsZero()
		if ok {
			out.Covered = append(out.Covered, [2]int64{r.from, r.to})
			out.Silences = append(out.Silences, r.silences...)
			out.Cuts = append(out.Cuts, r.cuts...)
		}
		var need bool
		switch {
		case r == nil:
			// まだ解析していない
			need, out.Pending = true, true
		case !ok:
			// 解析できなかった。しばらくしたらやり直す
			need = l.now().Sub(r.failedAt) >= chunkRetryAfter
			out.Pending = need
		case rFirst+int64(r.count) < last:
			// 解析したあとにセグメントが増えた（いま受信しているまとまり）。
			// 増えるたびに解析し直さず、まとまりが終わったか、ある程度たまったら解析し直す。解析した分は出す
			ended := last%chunkSegments == 0 || i < len(groups)-1
			need = ended || last-(rFirst+int64(r.count)) >= edgeRegrow
		}
		if !need {
			continue
		}
		// 前のセグメントがつながっていれば足す（まとまりの切れ目をまたぐ無音のため）
		withPrev := g
		if i > 0 {
			prev := groups[i-1][len(groups[i-1])-1]
			if prevSeq, _ := segmentSeq(prev.Name); prevSeq == first-1 && !g[0].Discontinuity && g[0].Start.Sub(prev.End()) <= liveGap {
				withPrev = append([]timeshift.Segment{prev}, g...)
			}
		}
		job := chunkJob{key: key, first: first, count: len(g), segs: withPrev}
		id := jobID(key, first)
		// 待っている間にセグメントが増えたら、増えた分で解析する
		if j := slices.IndexFunc(l.queue, func(q chunkJob) bool { return jobID(q.key, q.first) == id }); j >= 0 {
			l.queue[j] = job
			continue
		}
		if l.queued[id] {
			continue
		}
		l.queued[id] = true
		l.queue = append(l.queue, job)
		queuedJob = true
	}
	if queuedJob {
		select {
		case l.wake <- struct{}{}:
		default:
		}
	}
	out.Silences = mergeRanges(out.Silences)
	slices.Sort(out.Cuts)
	out.Cuts = slices.Compact(out.Cuts)
	out.Covered = mergeRanges(out.Covered)
	return out
}

// Run は頼まれたまとまりを 1 つずつ解析する。ctx が終わるまで戻らない
func (l *Live) Run(ctx context.Context) {
	for {
		l.mu.Lock()
		var job chunkJob
		ok := len(l.queue) > 0
		if ok {
			// 新しいまとまり（いま見ているあたり）を先に
			i := 0
			for j, q := range l.queue {
				if q.segs[0].Start.After(l.queue[i].segs[0].Start) {
					i = j
				}
			}
			job = l.queue[i]
			l.queue = slices.Delete(l.queue, i, i+1)
		}
		l.mu.Unlock()
		if !ok {
			select {
			case <-ctx.Done():
				return
			case <-l.wake:
				continue
			}
		}
		r := l.analyze(ctx, job)
		l.mu.Lock()
		delete(l.queued, jobID(job.key, job.first))
		if l.results[job.key] == nil {
			l.results[job.key] = map[int64]*chunkResult{}
		}
		// 失敗しても、前に解析できた分は残す
		if old := l.results[job.key][job.first]; r.failedAt.IsZero() || old == nil || !old.failedAt.IsZero() {
			l.results[job.key][job.first] = r
		}
		l.mu.Unlock()
		if ctx.Err() != nil {
			return
		}
	}
}

func jobID(key string, first int64) string { return key + ":" + strconv.FormatInt(first, 10) }

// findResult は first 番から始まるまとまりの結果と、その結果の先頭の番号。
// 巻き戻せる範囲の端で古いセグメントが消えると、まとまりの先頭がずれるので、同じ区切りの中で first を含む結果を探す
func findResult(results map[int64]*chunkResult, first int64) (*chunkResult, int64) {
	for s := first; s >= first-first%chunkSegments; s-- {
		r := results[s]
		if r == nil {
			continue
		}
		if s == first || (r.failedAt.IsZero() && s+int64(r.count) > first) {
			return r, s
		}
	}
	return nil, 0
}

func (l *Live) analyze(ctx context.Context, job chunkJob) *chunkResult {
	ctx, cancel := context.WithTimeout(ctx, chunkTimeout)
	defer cancel()
	failed := &chunkResult{count: job.count, failedAt: l.now()}
	paths := make([]string, 0, len(job.segs))
	for _, s := range job.segs {
		p, ok := l.win.SegmentPath(job.key, s.Name)
		if !ok {
			// 古くなって消えた
			return failed
		}
		paths = append(paths, p)
	}
	var signals Signals
	err := l.gate.Do(ctx, func() error {
		var err error
		signals, err = l.run(ctx, []string{"-i", "concat:" + strings.Join(paths, "|")}, Options{})
		return err
	})
	if err != nil {
		l.logger.Debug("ライブの CM の手がかりを解析できません", "key", job.key, "seq", job.first, "err", err)
		return failed
	}
	base := job.segs[0].Start
	ms := func(sec float64) int64 { return base.Add(time.Duration(sec * float64(time.Second))).UnixMilli() }
	// 足した前のセグメントは含めない（無音はまたいでいれば残す）
	g := job.segs[len(job.segs)-job.count:]
	from, to := g[0].Start.UnixMilli(), g[len(g)-1].End().UnixMilli()
	r := &chunkResult{count: job.count, from: from, to: to, silences: [][2]int64{}, cuts: []int64{}}
	for _, s := range signals.Silences {
		a, b := ms(s[0]), ms(s[1])
		if b >= from && a <= to {
			r.silences = append(r.silences, [2]int64{a, b})
		}
	}
	for _, c := range signals.Cuts {
		if t := ms(c); t >= from && t <= to {
			r.cuts = append(r.cuts, t)
		}
	}
	return r
}

func (l *Live) pruneLocked() {
	cutoff := l.now().Add(-liveKeep).UnixMilli()
	for key, m := range l.results {
		for first, r := range m {
			if r.to < cutoff || (!r.failedAt.IsZero() && r.failedAt.UnixMilli() < cutoff) {
				delete(m, first)
			}
		}
		if len(m) == 0 {
			delete(l.results, key)
		}
	}
}

// mergeRanges は区間を始まりの順に並べ、重なる（50 ミリ秒以内で接する）ものをつなげる
func mergeRanges(rs [][2]int64) [][2]int64 {
	slices.SortFunc(rs, func(a, b [2]int64) int { return int(a[0] - b[0]) })
	out := rs[:0]
	for _, r := range rs {
		if n := len(out); n > 0 && r[0] <= out[n-1][1]+50 {
			out[n-1][1] = max(out[n-1][1], r[1])
			continue
		}
		out = append(out, r)
	}
	return out
}
