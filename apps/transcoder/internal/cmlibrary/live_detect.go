package cmlibrary

import (
	"context"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pithos-day/cm-detect/cmprint"
	"github.com/pithos-day/cm-detect/cmvprint"
)

// ライブの CM を、集めた CM の音の指紋で見つける。映像の指紋でも見つける（live_video.go）。巻き戻し用に残したセグメント（見た区間だけ）の音を
// まとまりごとに指紋にし、集めた CM と照らし合わせる。指紋はまとまりごとに覚えておき、CM が増えたら照らし合わせ直す
// （巻き戻せる 3 時間の音を何度もデコードし直さない）。まとまりの切れ目をまたぐ CM のため、前のセグメントを 1 本足して指紋にする

const (
	// まとまりのセグメントの数（2 秒のセグメントで 1 分）
	liveChunkSegments = 30
	// 1 つのまとまりの音をデコードする時間の上限
	liveChunkTimeout = time.Minute
	// デコードできなかったまとまりは、しばらくやり直さない
	liveChunkRetryAfter = time.Minute
	// これより古いまとまりは忘れる（巻き戻せる 3 時間より少し長く）
	liveChunkKeep = 3*time.Hour + 15*time.Minute
	// いま受信しているまとまりは、指紋にしたあとにこの本数のセグメントが増えたら作り直す。
	// CM が続けて流れるとき、次の CM を早く見つけられるよう、1 本ごとに作り直す
	liveEdgeRegrow = 1
	// 一致とみなす、時刻のずれがそろったハッシュの数
	liveMinVotes = cmprint.MinVotes
	// 一致したハッシュがこれより短い間にしかなければ、たまたまそろったとみなす
	liveMinSpan = time.Second
	// 一致したハッシュが途切れた所からこの間に無音（CM の切れ目）があれば、長さの違う同じ CM（15 秒と 30 秒など）とみなして、
	// 一致した所で区切る（始まりも同じ）。同じ CM を編集し直したものは、違う所で一致が数秒途切れても音は続くので、区切らない
	liveBoundSlack = 3 * time.Second
	// 無音が見つからなくても、一致が途切れた先をこれだけ聞けば区切る（切れ目に無音のない放送）
	liveBoundFallback = 8 * time.Second
	// 一致したハッシュの時刻は音の山の組の始まりなので、無音は途切れた所の少し手前から探す（ミリ秒）
	liveSilenceNear = 500
	// 無音のあとこれだけ照らし合わせて一致しなければ、CM の切れ目とみなす（CM の中の短い間と取り違えない。ミリ秒）
	liveSilenceAfter = 1000
)

// LiveSegments は巻き戻し用に残しているセグメント。呼ぶ側が渡す
type LiveSegments interface {
	Window(key string, from, to time.Time) []Segment
	SegmentPath(key, name string) (string, bool)
}

// LiveAudio は TS のセグメントをつなげた音（FFmpeg）
type LiveAudio interface {
	SegmentsAudio(ctx context.Context, paths []string, from, seconds float64) ([]int16, error)
}

// LiveFilter は、どの集めた CM で見つけるか（CM の設定）
type LiveFilter struct {
	// UseUnjudged なら、まだ判定していない CM のうち MinPrograms 本以上の番組で流れたものも使う
	UseUnjudged bool
	MinPrograms int
}

// LiveCM はライブの CM の区間。時刻は放送時刻（Unix ミリ秒）
type LiveCM struct {
	Ranges [][2]int64 `json:"ranges"`
	// Covered は照らし合わせを終えた区間
	Covered [][2]int64 `json:"covered"`
	// Pending はまだ照らし合わせていない区間がある
	Pending bool `json:"pending"`
}

// liveHit はまとまりの中で見つかった CM。時刻は放送時刻（ミリ秒）
type liveHit struct {
	id string
	// start は CM の始まり、first・last は一致したハッシュの最初と最後
	start, first, last int64
	votes              int
	// video は映像の指紋で見つけた（1 コマでも CM とみなす）
	video bool
}

type liveChunk struct {
	count    int
	from, to int64
	// hashes は前のセグメントを足した音の指紋。時刻は base（ミリ秒）からのコマ
	base   int64
	hashes []cmprint.Hash
	// gen は hits を照らし合わせたときの集めた CM の版
	gen      uint64
	hits     []liveHit
	failedAt time.Time
	// silences は無音（CM の切れ目）。時刻は放送時刻（ミリ秒）
	silences [][2]int64
}

type liveJob struct {
	key   string
	first int64
	count int
	segs  []Segment
}

// LiveDetector はライブのセグメントを、まとまりごとに指紋にして覚えておく
type LiveDetector struct {
	lib    *Library
	win    LiveSegments
	audio  LiveAudio
	logger *slog.Logger
	now    func() time.Time

	mu     sync.Mutex
	chunks map[string]map[int64]*liveChunk
	queued map[string]bool
	queue  []liveJob
	wake   chan struct{}

	// 映像の指紋（UseVideo）。vsegs は指紋にしたセグメント（key・セグメントの名前ごと）、watching は画面に最後に聞かれた時刻
	video    LiveVideo
	vsegs    map[string]map[string]*videoSeg
	vqueued  map[string]bool
	vqueue   []videoJob
	vwake    chan struct{}
	watching map[string]time.Time
	// direct は変換から受け取ったコマで照らし合わせた区間（key ごとに時刻の順）
	direct map[string][]*videoSeg

	// directAudio は変換から受け取った音で照らし合わせた区間（key ごとに時刻の順、live_sound.go）
	directAudio map[string][]*audioPiece
	// waitPrints なら、変換から受け取ったコマと音を溜めずに、指紋にし終えるのを待つ（テスト用）
	waitPrints bool

	// changed は区間が変わったかもしれないときに閉じて、作り直す（Changed）
	changed chan struct{}
}

func NewLiveDetector(lib *Library, win LiveSegments, audio LiveAudio, logger *slog.Logger) *LiveDetector {
	return &LiveDetector{lib: lib, win: win, audio: audio, logger: logger, now: time.Now,
		chunks: map[string]map[int64]*liveChunk{}, queued: map[string]bool{}, wake: make(chan struct{}, 1), changed: make(chan struct{}),
		directAudio: map[string][]*audioPiece{}}
}

func segmentSeq(name string) (int64, bool) {
	n, err := strconv.ParseInt(strings.TrimSuffix(name, ".ts"), 10, 64)
	return n, err == nil
}

// liveChunks は segs をまとまりに分ける。まとまりは同じ番号の区切りの中で、つながっているセグメント
func liveChunks(segs []Segment) [][]Segment {
	var out [][]Segment
	var prevSeq int64 = -1
	var prevEnd time.Time
	for _, s := range segs {
		seq, ok := segmentSeq(s.Name)
		if !ok {
			continue
		}
		joined := len(out) > 0 && seq/liveChunkSegments == prevSeq/liveChunkSegments && follows(s, seq, prevSeq, prevEnd)
		if joined {
			out[len(out)-1] = append(out[len(out)-1], s)
		} else {
			out = append(out, []Segment{s})
		}
		prevSeq, prevEnd = seq, s.End()
	}
	return out
}

// findChunk は first 番から始まるまとまりと、その先頭の番号。
// 巻き戻せる範囲の端で古いセグメントが消えると、まとまりの先頭がずれるので、同じ区切りの中で first を含むものを探す
func findChunk(chunks map[int64]*liveChunk, first int64) (*liveChunk, int64) {
	for s := first; s >= first-first%liveChunkSegments; s-- {
		c := chunks[s]
		if c == nil {
			continue
		}
		if s == first || (c.failedAt.IsZero() && s+int64(c.count) > first) {
			return c, s
		}
	}
	return nil, 0
}

// follows は、番号 seq のセグメント s が、番号 prevSeq で prevEnd に終わるセグメントに途切れずつながるか
func follows(s Segment, seq, prevSeq int64, prevEnd time.Time) bool {
	return seq == prevSeq+1 && !s.Discontinuity && s.Start.Sub(prevEnd) <= liveGap
}

// Get は key の from〜to の CM の区間。指紋にしていないまとまりがあれば、作るのを頼んで Pending にする。
// 変換から受け取った音で照らし合わせた区間（live_sound.go）のセグメントは、まとまりから除く
func (d *LiveDetector) Get(key string, from, to time.Time, filter LiveFilter) LiveCM {
	segs := d.win.Window(key, from.Add(-10*time.Second), to)
	groups := liveChunks(segs)
	out := LiveCM{Ranges: [][2]int64{}, Covered: [][2]int64{}}
	targets, gen := d.lib.liveTargets(filter)
	var vi cmvprint.Index
	if d.video != nil {
		vi = d.lib.videoIndex()
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	d.pruneLocked()
	chunks := d.chunks[key]
	hits, directCovered, silences, skip := d.directAudioLocked(key, from.UnixMilli(), gen)
	queuedJob := false
	for i, whole := range groups {
		if whole[len(whole)-1].End().Before(from) {
			continue
		}
		// 音で照らし合わせた区間の外にあるセグメントだけを、まとまりにする
		begin, end := len(whole), 0
		for k, s := range whole {
			if !spanCovered(skip, s.Start.UnixMilli(), s.End().UnixMilli()) {
				begin, end = min(begin, k), k+1
			}
		}
		if begin >= end {
			continue
		}
		group := whole[begin:end]
		first, _ := segmentSeq(group[0].Name)
		last := first + int64(len(group))
		chunk, chunkFirst := findChunk(chunks, first)
		usable := chunk != nil && chunk.failedAt.IsZero()
		if usable {
			if chunk.gen != gen {
				chunk.hits, chunk.gen = d.lib.matchLive(chunk.hashes, chunk.base)
			}
			out.Covered = append(out.Covered, [2]int64{chunk.from, chunk.to})
			hits = append(hits, chunk.hits...)
			silences = append(silences, chunk.silences...)
		}
		var need bool
		switch {
		case chunk == nil:
			need, out.Pending = true, true
		case !usable:
			need = d.now().Sub(chunk.failedAt) >= liveChunkRetryAfter
			out.Pending = out.Pending || need
		case chunkFirst+int64(chunk.count) < last:
			// 指紋にしたあとにセグメントが増えた（いま受信しているまとまり）。liveEdgeRegrow 本増えるか、まとまりが終わったら作り直す
			ended := last%liveChunkSegments == 0 || i < len(groups)-1 || end < len(whole)
			need = ended || last-(chunkFirst+int64(chunk.count)) >= liveEdgeRegrow
		}
		if !need {
			continue
		}
		withPrev := group
		if begin > 0 {
			withPrev = whole[begin-1 : end]
		} else if i > 0 {
			prev := groups[i-1][len(groups[i-1])-1]
			if prevSeq, _ := segmentSeq(prev.Name); follows(group[0], first, prevSeq, prev.End()) {
				withPrev = append([]Segment{prev}, group...)
			}
		}
		job := liveJob{key: key, first: first, count: len(group), segs: withPrev}
		id := key + ":" + strconv.FormatInt(first, 10)
		if j := slices.IndexFunc(d.queue, func(q liveJob) bool { return q.key == key && q.first == first }); j >= 0 {
			d.queue[j] = job
			continue
		}
		if d.queued[id] {
			continue
		}
		d.queued[id] = true
		d.queue = append(d.queue, job)
		queuedJob = true
	}
	if queuedJob {
		select {
		case d.wake <- struct{}{}:
		default:
		}
	}
	covered := liveCovered{audio: mergeMs(append(out.Covered, directCovered...)), silences: silences}
	if d.video != nil {
		vhits, vcovered := d.getVideoLocked(key, segs, from, vi)
		hits = append(hits, vhits...)
		covered.video = mergeMs(vcovered)
	}
	out.Covered = mergeMs(append(slices.Clone(covered.audio), covered.video...))
	out.Ranges = liveRanges(hits, targets, covered, from.UnixMilli())
	return out
}

// liveRanges は見つかった CM のうち targets（ID ごとの長さ）に入るものの区間を、from より後に収めてつなげる。
// 同じ CM の同じ始まりは、まとまりをまたいでいても 1 つにまとめる。
// 終わりは頼まれた区間の終わり（いま）で切らず、CM の長さの分まで返す。ライブで見ているときに、次に聞き直すまでの間に
// 区間の終わりへ追いついて、CM の途中で CM でなくなるのを防ぐ
// liveCovered は照らし合わせを終えた区間（音と映像で別に）
type liveCovered struct {
	audio, video [][2]int64
	// silences は聞いた音の中の無音（CM の切れ目）
	silences [][2]int64
}

func liveRanges(hits []liveHit, targets map[string]float64, covered liveCovered, from int64) [][2]int64 {
	type key struct {
		id    string
		start int64
	}
	// 始まりは 0.5 秒の幅でまとめる（まとまりごとに少しずれる）
	merged := map[key]*liveHit{}
	var order []key
	for _, h := range hits {
		if _, ok := targets[h.id]; !ok {
			continue
		}
		k := key{h.id, h.start / 500}
		var m *liveHit
		for _, d := range []int64{0, -1, 1} {
			if m = merged[key{h.id, k.start + d}]; m != nil {
				break
			}
		}
		if m == nil {
			merged[k] = &liveHit{id: h.id, start: h.start, first: h.first, last: h.last, votes: h.votes, video: h.video}
			order = append(order, k)
			continue
		}
		m.first, m.last = min(m.first, h.first), max(m.last, h.last)
		m.votes += h.votes
		m.video = m.video || h.video
	}
	// 一致が途切れた先を聞いたかは、見つけた指紋（音か映像か）で照らし合わせた区間で決める。
	// 映像は音より先に進むので、映像の区間で音だけの一致を区切ると、CM の途中で CM でなくなる
	heard := func(h *liveHit, a, b int64) bool {
		c := covered.audio
		if h.video {
			c = covered.video
		}
		return slices.ContainsFunc(c, func(r [2]int64) bool { return r[0] <= a && b <= r[1] })
	}
	// 一致が last で途切れたあと、slack の間に無音が始まり、その無音の先まで照らし合わせても一致していないか
	silentAfter := func(h *liveHit, last, slack int64) bool {
		return slices.ContainsFunc(covered.silences, func(r [2]int64) bool {
			return r[0] >= last-liveSilenceNear && r[0] <= last+slack && heard(h, last, r[1]+liveSilenceAfter)
		})
	}
	// 一致が first で始まる前、slack の間に無音が終わっているか
	silentBefore := func(h *liveHit, first, slack int64) bool {
		return slices.ContainsFunc(covered.silences, func(r [2]int64) bool {
			return r[1] >= first-slack && r[1] <= first+liveSilenceNear && heard(h, r[0]-liveSilenceAfter, first)
		})
	}
	slack, fallback := liveBoundSlack.Milliseconds(), liveBoundFallback.Milliseconds()
	var out [][2]int64
	for _, k := range order {
		h := merged[k]
		// 映像の指紋は 1 コマでも CM とみなす（違う CM や本編とは、はっきり離れる）
		if !h.video && h.last-h.first < liveMinSpan.Milliseconds() {
			continue
		}
		start, end := h.start, h.start+int64(math.Round(targets[h.id]*1000))
		// 一致が途切れたすぐ先に無音があるか、途切れた先を長く聞いていれば、そこで区切る（長さの違う同じ CM）
		// （無音で区切るときも、途切れた先を slack 聞くまで待つ。続けて流れる次の CM が見つかるまで、区間を途切れさせない）
		if h.last+slack < end && heard(h, h.last, h.last+slack) && (silentAfter(h, h.last, slack) || heard(h, h.last, h.last+fallback)) {
			end = h.last
		}
		if h.first-slack > start && heard(h, h.first-slack, h.first) && (silentBefore(h, h.first, slack) || heard(h, h.first-fallback, h.first)) {
			start = h.first
		}
		if a, b := max(start, from), end; b > a {
			out = append(out, [2]int64{a, b})
		}
	}
	if out == nil {
		return [][2]int64{}
	}
	return mergeMs(out)
}

// Run は頼まれたまとまりを 1 つずつ指紋にする（新しいまとまりから）。ctx が終わるまで戻らない
func (d *LiveDetector) Run(ctx context.Context) {
	for {
		d.mu.Lock()
		ok := len(d.queue) > 0
		var job liveJob
		if ok {
			i := 0
			for j, q := range d.queue {
				if q.segs[0].Start.After(d.queue[i].segs[0].Start) {
					i = j
				}
			}
			job = d.queue[i]
			d.queue = slices.Delete(d.queue, i, i+1)
		}
		d.mu.Unlock()
		if !ok {
			select {
			case <-ctx.Done():
				return
			case <-d.wake:
				continue
			}
		}
		c := d.analyze(ctx, job)
		d.mu.Lock()
		delete(d.queued, job.key+":"+strconv.FormatInt(job.first, 10))
		if d.chunks[job.key] == nil {
			d.chunks[job.key] = map[int64]*liveChunk{}
		}
		// 失敗しても、前に作れた分は残す
		if old := d.chunks[job.key][job.first]; c.failedAt.IsZero() || old == nil || !old.failedAt.IsZero() {
			d.chunks[job.key][job.first] = c
		}
		d.notifyLocked()
		d.mu.Unlock()
		if ctx.Err() != nil {
			return
		}
	}
}

func (d *LiveDetector) analyze(ctx context.Context, job liveJob) *liveChunk {
	ctx, cancel := context.WithTimeout(ctx, liveChunkTimeout)
	defer cancel()
	failed := &liveChunk{count: job.count, failedAt: d.now()}
	paths := make([]string, 0, len(job.segs))
	var seconds float64
	for _, s := range job.segs {
		p, ok := d.win.SegmentPath(job.key, s.Name)
		if !ok {
			return failed
		}
		paths = append(paths, p)
		seconds += s.Duration
	}
	pcm, err := d.audio.SegmentsAudio(ctx, paths, 0, seconds+1)
	if err != nil {
		d.logger.Debug("ライブの音を指紋にできません", "key", job.key, "seq", job.first, "err", err)
		return failed
	}
	g := job.segs[len(job.segs)-job.count:]
	c := &liveChunk{count: job.count, from: g[0].Start.UnixMilli(), to: g[len(g)-1].End().UnixMilli(),
		base: job.segs[0].Start.UnixMilli(), hashes: cmprint.FromPCM(pcm)}
	var sd silenceDetector
	for i := 0; i+audioBlock <= len(pcm); i += audioBlock {
		if r, ok := sd.add(int64(i), pcm[i:i+audioBlock]); ok {
			c.silences = append(c.silences, sampleSpan(c.base, r))
		}
	}
	c.hits, c.gen = d.lib.matchLive(c.hashes, c.base)
	// 一致とみなす票の数を実際の放送で決めるため、一致した票と長さを残す
	for _, h := range c.hits {
		d.logger.Debug("ライブの音が集めた CM と一致しました", "key", job.key, "id", h.id, "votes", h.votes,
			"span", time.Duration(h.last-h.first)*time.Millisecond, "hashes", len(c.hashes))
	}
	return c
}

func (d *LiveDetector) pruneLocked() {
	cutoff := d.now().Add(-liveChunkKeep).UnixMilli()
	for key, m := range d.chunks {
		for first, c := range m {
			// 作れなかったまとまりは区間（to）を持たないので、作れなかった時刻で忘れる（すぐ忘れると、聞かれるたびに作り直す）
			if (c.failedAt.IsZero() && c.to < cutoff) || (!c.failedAt.IsZero() && c.failedAt.UnixMilli() < cutoff) {
				delete(m, first)
			}
		}
		if len(m) == 0 {
			delete(d.chunks, key)
		}
	}
	d.pruneVideoLocked(cutoff)
	d.pruneDirectLocked(cutoff)
	d.pruneDirectAudioLocked(cutoff)
}

// matchLive は指紋（時刻は base ミリ秒からのコマ）の中で見つかった集めた CM と、照らし合わせた集めた CM の版
func (l *Library) matchLive(query []cmprint.Hash, base int64) ([]liveHit, uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.liveHitsLocked(l.index.Match(query, liveMinVotes), base), l.gen
}

// tallyLive は matchLive を、票 t に指紋を数え足して求める。t が集めた CM の版 gen の票なら added だけを、
// そうでなければ（CM が変わった・まだ数えていない）票を作り直して all を数える。返す版は t の版
func (l *Library) tallyLive(t *cmprint.Tally, gen uint64, all, added []cmprint.Hash, base int64) ([]liveHit, *cmprint.Tally, uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if t == nil || gen != l.gen {
		t, added = cmprint.NewTally(liveMinVotes), all
	}
	l.index.Count(t, added)
	return l.liveHitsLocked(t.Matches(), base), t, l.gen
}

func (l *Library) liveHitsLocked(matches []cmprint.Match, base int64) []liveHit {
	ms := func(t int32) int64 { return base + int64(math.Round(float64(t)/cmprint.FramesPerSecond*1000)) }
	var out []liveHit
	for _, m := range matches {
		id, ok := l.byKey[m.ID]
		if !ok {
			continue
		}
		out = append(out, liveHit{id: id, start: ms(m.Offset), first: ms(m.First), last: ms(m.Last), votes: m.Votes})
	}
	return out
}

// liveTargets はライブの CM を見つけるのに使う集めた CM（ID ごとの長さ）と、集めた CM の版。
// CM と判定したものは使い、CM でないと判定したものは使わない
func (l *Library) liveTargets(f LiveFilter) (map[string]float64, uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[string]float64{}
	for id, it := range l.items {
		e := it.entry
		if e.Verdict == IsCM || (e.Verdict == Unjudged && f.UseUnjudged && len(e.Programs) >= f.MinPrograms) {
			out[id] = e.Duration
		}
	}
	return out, l.gen
}

// Changed は、区間が変わったかもしれないとき（指紋にし終えた・コマが集めた CM と一致した）に閉じるチャネル。
// 閉じたら、もう一度 Changed を呼んで次を待つ
func (d *LiveDetector) Changed() <-chan struct{} {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.changed
}

func (d *LiveDetector) notifyLocked() {
	close(d.changed)
	d.changed = make(chan struct{})
}
