package cmsignal

import (
	"context"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ライブの局ロゴ。録画は 1 本の全体からロゴの型を作るが、ライブの巻き戻せる 3 時間には番組がいくつも入り、
// 番組ごとにロゴが違う。そこで liveLogoBlock ごとに、同じ番組（EPGStation の番組表）の前後 liveLogoReach の
// コマから型を作る（NewLogoModel）。区切りの中で番組が変われば、番組ごとに型を作る。
// コマ（画面の上の隅）は、まとまりを解析したときにまとまりごとのファイルに残す（1 分で 1.7MB）。
//
// 実際の録画を同じ局の順につなげて確かめたこと（5 分ごと・前後 30 分）:
//   - 見終わったあと（前後のコマがそろったあと）は、録画の全体から作った型とほぼ同じに見分けられる
//   - 見始めてすぐや番組が始まってすぐは前のコマがないので、型が作れないか弱く、CM を取りこぼす。
//     コマが増えるたびに作り直すので、時間がたてば良くなる
//   - 番組をまたいでコマを使うと、番組が変わった直後に前の番組のロゴで型ができ、新しい番組を CM とみなす。
//     番組表で区切ると起きない。番組表が一度も取れなければ区切らない
//   - 5 分より短い番組（ミニ番組など）は型を作るコマが足りず、見分けない

const (
	// 型を作る区切りの長さと、型を作るのに使う前後の時間
	liveLogoBlock = 5 * time.Minute
	liveLogoReach = 30 * time.Minute
	// 型を作るのに要るコマの数（1 秒ごと）
	liveLogoMinFrames = 300
	// 型を作るのに使うコマの数の上限（多ければ間引く）
	liveLogoSample = 1200
	// 型を作ったときより、使えるコマがこの割合だけ増えたら作り直す
	liveLogoRegrow = 1.2
	// 番組表を取り直す間隔と、取れなかったときにやり直すまでの間隔
	liveProgramsRefresh = 10 * time.Minute
	liveProgramsRetry   = time.Minute
)

// ProgramSource はチャンネルの from から先の番組の放送時間（[始まり, 終わり] の Unix ミリ秒）
type ProgramSource func(ctx context.Context, channelID int64, from time.Time) ([][2]int64, error)

// wholeProgram は番組表が取れないときの、区切らない番組
var wholeProgram = [2]int64{math.MinInt64 / 2, math.MaxInt64 / 2}

// programCache はチャンネルの番組表。ok は一度でも取れたか（取れなくなっても前の番組表を使う）、next は次に取り直す時刻
type programCache struct {
	next     time.Time
	programs [][2]int64
	ok       bool
}

// programModel は区切りの中の 1 つの番組のロゴの型。built は型を作ったときに使えたコマの数
type programModel struct {
	built int
	model *LogoModel
}

// blockModel は 1 つの区切りの、番組ごとのロゴの型と、まとまりごとの度合い
type blockModel struct {
	// programs は型を作り度合いを出したときの、区切りにかかる番組（変われば度合いを出し直す）
	programs [][2]int64
	models   map[int64]*programModel
	// scores はまとまりごとの度合い（型のある番組の分だけ）、scored はそのときのまとまりのコマの数
	scores map[int64][]LiveScores
	scored map[int64]int
}

// logoJob は区切りの型を作り直すか、度合いを出していないまとまりの度合いを出す仕事
type logoJob struct {
	key   string
	block int64
}

func blockOf(ms int64) int64 { return ms / liveLogoBlock.Milliseconds() }

// frameFile はまとまりのコマを残すファイル
func (l *Live) frameFile(key string, first int64) string {
	safe := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, key)
	return filepath.Join(l.frameDir, safe, strconv.FormatInt(first, 10)+".bin")
}

const cornersBytes = 2 * LogoCornerW * LogoCornerH

func writeFrames(path string, frames []corners) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	buf := make([]byte, 0, len(frames)*cornersBytes)
	for _, f := range frames {
		buf = append(buf, f[0]...)
		buf = append(buf, f[1]...)
	}
	return os.WriteFile(path, buf, 0o644)
}

// readFrames はファイルのコマのうち、keep が true の番号のものを読む
func readFrames(path string, n int, keep func(i int) bool) ([]corners, []int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	var out []corners
	var idx []int
	for i := range n {
		if !keep(i) {
			continue
		}
		buf := make([]byte, cornersBytes)
		if _, err := f.ReadAt(buf, int64(i)*cornersBytes); err != nil {
			if err == io.EOF {
				break
			}
			return out, idx, err
		}
		out = append(out, corners{buf[:cornersBytes/2], buf[cornersBytes/2:]})
		idx = append(idx, i)
	}
	return out, idx, nil
}

// programsLocked は key のチャンネルの番組。まだ取っていなければ nil
func (l *Live) programsLocked(key string) [][2]int64 {
	c := l.programs[l.channels[key]]
	if c == nil {
		return nil
	}
	if !c.ok || l.channels[key] <= 0 {
		return [][2]int64{wholeProgram}
	}
	return c.programs
}

// programAt は t（ミリ秒）の番組。番組表にない時刻は、その時刻だけの番組とみなす（型を作らない）
func programAt(programs [][2]int64, t int64) [2]int64 {
	for _, p := range programs {
		if p[0] <= t && t < p[1] {
			return p
		}
	}
	return [2]int64{t, t + 1}
}

// window は区切り block の番組 p の型を作るのに使う時間
func window(block int64, p [2]int64) (int64, int64) {
	from := block*liveLogoBlock.Milliseconds() - liveLogoReach.Milliseconds()
	to := (block+1)*liveLogoBlock.Milliseconds() + liveLogoReach.Milliseconds()
	return max(from, p[0]), min(to, p[1])
}

// framesIn は key のまとまりのうち、from〜to のコマの数
func (l *Live) framesInLocked(key string, from, to int64) int {
	n := 0
	for _, r := range l.results[key] {
		if r.frames == 0 || !r.failedAt.IsZero() {
			continue
		}
		a := max(from, r.frameFrom)
		b := min(to, r.frameFrom+int64(r.frames)*1000)
		if b > a {
			n += int((b - a + 999) / 1000)
		}
	}
	return n
}

// blockPrograms は区切りにかかる番組
func blockPrograms(programs [][2]int64, block int64) [][2]int64 {
	bs, be := block*liveLogoBlock.Milliseconds(), (block+1)*liveLogoBlock.Milliseconds()
	var out [][2]int64
	for _, p := range programs {
		if p[0] < be && p[1] > bs {
			out = append(out, p)
		}
	}
	return out
}

// needLogoLocked は、区切りの型を作り直すか、度合いを出していないまとまりがあるか
func (l *Live) needLogoLocked(key string, block int64) bool {
	if c := l.programs[l.channels[key]]; c == nil || !l.now().Before(c.next) {
		return true
	}
	bm := l.models[key][block]
	programs := blockPrograms(l.programsLocked(key), block)
	if bm != nil && !slices.Equal(bm.programs, programs) {
		return true
	}
	for _, p := range programs {
		from, to := window(block, p)
		n := l.framesInLocked(key, from, to)
		var built int
		if bm != nil && bm.models[p[0]] != nil {
			built = bm.models[p[0]].built
		}
		if n >= liveLogoMinFrames && (built == 0 || float64(n) >= float64(built)*liveLogoRegrow) {
			return true
		}
	}
	if bm == nil {
		return false
	}
	for first, r := range l.results[key] {
		if r.frames > 0 && r.failedAt.IsZero() && blockOf(r.frameFrom) == block && bm.scored[first] != r.frames {
			return true
		}
	}
	return false
}

// refreshPrograms は key のチャンネルの番組表を、古ければ取り直す
func (l *Live) refreshPrograms(ctx context.Context, key string) {
	l.mu.Lock()
	ch := l.channels[key]
	c := l.programs[ch]
	l.mu.Unlock()
	if c != nil && l.now().Before(c.next) {
		return
	}
	// 取れなければ前の番組表を使い（一度も取れていなければ区切らない）、少しあとで取り直す
	next := &programCache{next: l.now().Add(liveProgramsRetry)}
	if c != nil {
		next.programs, next.ok = c.programs, c.ok
	}
	if l.programSource != nil && ch > 0 {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		programs, err := l.programSource(ctx, ch, l.now().Add(-liveKeep))
		cancel()
		if err != nil {
			l.logger.Warn("番組表を取れません。取れるまで局ロゴの型を前の番組表で（一度も取れていなければ番組で区切らずに）作ります", "channelId", ch, "err", err)
		} else {
			keep := l.now().Add(-liveKeep).UnixMilli()
			next = &programCache{next: l.now().Add(liveProgramsRefresh), programs: mergePrograms(next.programs, programs, keep), ok: true}
		}
	} else {
		next.next = l.now().Add(liveProgramsRefresh)
	}
	l.mu.Lock()
	l.programs[ch] = next
	l.mu.Unlock()
}

// mergePrograms は取り直した番組表 fresh に、前の番組表 old のうち fresh と重ならず keep（ミリ秒）より後に終わる番組を足す。
// EPGStation の番組表には終わった番組が入らないので、前の番組表で覚えておく
func mergePrograms(old, fresh [][2]int64, keep int64) [][2]int64 {
	out := slices.Clone(fresh)
	for _, p := range old {
		if p[1] > keep && !slices.ContainsFunc(fresh, func(f [2]int64) bool { return f[0] < p[1] && p[0] < f[1] }) {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b [2]int64) int { return int(min(max(a[0]-b[0], -1), 1)) })
	return out
}

type chunkFrames struct {
	first     int64
	frameFrom int64
	frames    int
}

// runLogo は区切りの型を（要れば番組ごとに作り直して）、区切りのまとまりの度合いを出す。
// Run の中で動く（まとまりの解析と同時には動かない）
func (l *Live) runLogo(ctx context.Context, job logoJob) {
	l.refreshPrograms(ctx, job.key)
	l.mu.Lock()
	programs := blockPrograms(l.programsLocked(job.key), job.block)
	old := l.models[job.key][job.block]
	// 番組が変わったら、今の番組の型だけ残して、区切りのまとまりの度合いを出し直す
	changed := old != nil && !slices.Equal(old.programs, programs)
	var chunks []chunkFrames
	for first, r := range l.results[job.key] {
		if r.frames > 0 && r.failedAt.IsZero() {
			chunks = append(chunks, chunkFrames{first: first, frameFrom: r.frameFrom, frames: r.frames})
		}
	}
	type rebuild struct {
		p        [2]int64
		from, to int64
		n        int
	}
	var rebuilds []rebuild
	for _, p := range programs {
		from, to := window(job.block, p)
		n := l.framesInLocked(job.key, from, to)
		built := 0
		if old != nil && old.models[p[0]] != nil {
			built = old.models[p[0]].built
		}
		if n >= liveLogoMinFrames && (built == 0 || float64(n) >= float64(built)*liveLogoRegrow) {
			rebuilds = append(rebuilds, rebuild{p: p, from: from, to: to, n: n})
		}
	}
	l.mu.Unlock()

	bm := &blockModel{programs: programs, models: map[int64]*programModel{}, scores: map[int64][]LiveScores{}, scored: map[int64]int{}}
	if old != nil {
		for k, v := range old.models {
			if slices.ContainsFunc(programs, func(p [2]int64) bool { return p[0] == k }) {
				bm.models[k] = v
			}
		}
		for k, v := range old.scores {
			bm.scores[k] = v
		}
		for k, v := range old.scored {
			bm.scored[k] = v
		}
	}
	for _, rb := range rebuilds {
		step := max(1, (rb.n+liveLogoSample-1)/liveLogoSample)
		var sample []corners
		for _, c := range chunks {
			frames, _, err := readFrames(l.frameFile(job.key, c.first), c.frames, func(i int) bool {
				t := c.frameFrom + int64(i)*1000
				return t >= rb.from && t < rb.to && (t/1000)%int64(step) == 0
			})
			if err == nil {
				sample = append(sample, frames...)
			}
		}
		bm.models[rb.p[0]] = &programModel{built: rb.n, model: NewLogoModel(sample)}
	}
	// 区切りのまとまりの度合い。型を作り直したら全部、そうでなければ増えたまとまりだけ
	for _, c := range chunks {
		if blockOf(c.frameFrom) != job.block || (len(rebuilds) == 0 && !changed && bm.scored[c.first] == c.frames) {
			continue
		}
		frames, idx, err := readFrames(l.frameFile(job.key, c.first), c.frames, func(int) bool { return true })
		if err != nil {
			continue
		}
		var pieces []LiveScores
		for k, f := range frames {
			t := c.frameFrom + int64(idx[k])*1000
			pm := bm.models[programAt(programs, t)[0]]
			if pm == nil || pm.model == nil {
				continue
			}
			v := float32(math.Round(float64(pm.model.Scores([]corners{f})[0])*100) / 100)
			if n := len(pieces); n > 0 && pieces[n-1].From+int64(len(pieces[n-1].Scores))*1000 == t {
				pieces[n-1].Scores = append(pieces[n-1].Scores, v)
			} else {
				pieces = append(pieces, LiveScores{From: t, Scores: []float32{v}})
			}
		}
		bm.scores[c.first] = pieces
		bm.scored[c.first] = c.frames
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.models[job.key] == nil {
		l.models[job.key] = map[int64]*blockModel{}
	}
	l.models[job.key][job.block] = bm
}

// logoPieces は Get で返す、まとまりの度合い（度合いを出したときからコマが増えていれば返さない）
func (bm *blockModel) logoPieces(first int64, frames int) []LiveScores {
	if bm == nil || bm.scored[first] != frames {
		return nil
	}
	return slices.Clone(bm.scores[first])
}
