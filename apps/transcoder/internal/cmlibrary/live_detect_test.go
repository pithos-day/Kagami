package cmlibrary

import (
	"context"
	"log/slog"
	"math"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pithos-day/cm-detect/cmprint"
)

// fakeLiveSegments は録画（videoFileID）を、放送時刻 start から 2 秒ずつのセグメント（番号.ts）にしたもの。
// セグメントのパスは fakeSegmentMedia が読める「録画の番号-セグメントの番号.ts」
type fakeLiveSegments struct {
	videoFileID int64
	start       time.Time
	seconds     float64
}

func (f fakeLiveSegments) Window(_ string, from, to time.Time) []Segment {
	var out []Segment
	for i := range int(f.seconds / liveSegment) {
		s := Segment{Name: strconv.Itoa(i) + ".ts", Start: f.start.Add(time.Duration(float64(i) * liveSegment * float64(time.Second))), Duration: liveSegment}
		if s.End().After(from) && s.Start.Before(to) {
			out = append(out, s)
		}
	}
	return out
}

func (f fakeLiveSegments) SegmentPath(_, name string) (string, bool) {
	return "/seg/" + strconv.FormatInt(f.videoFileID, 10) + "-" + name, true
}

// getSettled は指紋にし終えるまで Get を繰り返す
func getSettled(t *testing.T, d *LiveDetector, from, to time.Time, f LiveFilter) LiveCM {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		got := d.Get("live:1:720p:main", from, to, f)
		if !got.Pending {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("指紋にし終えません: %+v", got)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestLiveDetector は、ライブの音を集めた CM の指紋と照らし合わせて CM の区間を見つけることを確かめる。
// まとまり（1 分）の切れ目をまたぐ CM も、同じまとまりで 2 度流れた CM も見つける。
// CM が増えたら照らし合わせ直し、CM でないと判定したもの・まだ判定していないもの（設定による）は使わない
func TestLiveDetector(t *testing.T) {
	recs := map[int64]recording{
		// 集める録画: CM A・B・C
		10: makeRecording(part{1, 300, false}, part{101, 15, true}, part{102, 15, true}, part{103, 15, true}, part{2, 255, false}),
		// ライブ: B が 110〜125 秒（120 秒の切れ目をまたぐ）、A が 185〜200 秒と 210〜225 秒
		30: makeRecording(part{5, 110, false}, part{102, 15, true}, part{6, 60, false}, part{101, 15, true},
			part{7, 10, false}, part{101, 15, true}, part{8, 75, false}),
	}
	lib, err := Open(t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)
	seconds := float64(len(recs[30].pcm)) / cmprint.SampleRate
	d := NewLiveDetector(lib, fakeLiveSegments{30, start, seconds}, fakeSegmentMedia(recs), slog.New(slog.DiscardHandler))
	// 放送時刻を決めているので、いまもそれに合わせる（巻き戻せる範囲より古いまとまりとして消されないように）
	d.now = func() time.Time { return start.Add(time.Hour) }
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go d.Run(ctx)
	from, to := start, start.Add(time.Duration(seconds*float64(time.Second)))
	all := LiveFilter{UseUnjudged: true, MinPrograms: 1}

	got := getSettled(t, d, from, to, all)
	if len(got.Ranges) != 0 || len(got.Covered) != 1 || got.Covered[0] != [2]int64{from.UnixMilli(), to.UnixMilli()} {
		t.Fatalf("CM を集める前: %+v", got)
	}

	// CM を集めると、指紋を作り直さずに照らし合わせ直す
	h := NewHarvester(lib, fakeAnalyzer(recs), fakeMedia(recs))
	if res, err := h.Harvest(ctx, Request{RecordedID: 1, VideoFileID: 10, ChannelID: 1, ProgramName: "番組", StartAt: 1}); err != nil || res.Units != 3 {
		t.Fatalf("集める: %+v %v", res, err)
	}
	got = d.Get("live:1:720p:main", from, to, all)
	want := [][2]float64{{110, 125}, {185, 200}, {210, 225}}
	if !nearRanges(got.Ranges, start, want) {
		t.Errorf("CM の区間: %v、%v 秒のはず", sinceStart(got.Ranges, start), want)
	}

	// まだ判定していない CM を使わない設定・流れた番組が足りないときは使わない
	if got := d.Get("live:1:720p:main", from, to, LiveFilter{UseUnjudged: false, MinPrograms: 1}); len(got.Ranges) != 0 {
		t.Errorf("判定していない CM を使った: %v", sinceStart(got.Ranges, start))
	}
	if got := d.Get("live:1:720p:main", from, to, LiveFilter{UseUnjudged: true, MinPrograms: 2}); len(got.Ranges) != 0 {
		t.Errorf("1 番組でしか流れていない CM を使った: %v", sinceStart(got.Ranges, start))
	}
	// A を CM でないと判定すると A は使わない。B を CM と判定すると、判定していない CM を使わない設定でも使う
	for _, e := range lib.Entries() {
		switch {
		case math.Abs(e.Origin.Start-300) < 1:
			_, err = lib.Judge(e.ID, NotCM)
		case math.Abs(e.Origin.Start-315) < 1:
			_, err = lib.Judge(e.ID, IsCM)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	got = d.Get("live:1:720p:main", from, to, LiveFilter{})
	if !nearRanges(got.Ranges, start, [][2]float64{{110, 125}}) {
		t.Errorf("判定したあと: %v", sinceStart(got.Ranges, start))
	}
	// 頼んだ区間の外は返さない
	got = d.Get("live:1:720p:main", start.Add(115*time.Second), to, LiveFilter{})
	if !nearRanges(got.Ranges, start, [][2]float64{{115, 125}}) {
		t.Errorf("区間の途中から: %v", sinceStart(got.Ranges, start))
	}
	// 頼んだ区間の終わり（いま）で切らず、CM の長さの分まで返す（ライブで次に聞き直すまでに追いつかない）
	got = d.Get("live:1:720p:main", from, start.Add(118*time.Second), LiveFilter{})
	if !nearRanges(got.Ranges, start, [][2]float64{{110, 125}}) {
		t.Errorf("CM の途中まで: %v", sinceStart(got.Ranges, start))
	}
	// セグメントの音からも、CM の切れ目の無音（録画では 0.8 秒）を見つけておく
	d.mu.Lock()
	var silences [][2]int64
	for _, c := range d.chunks["live:1:720p:main"] {
		silences = append(silences, c.silences...)
	}
	d.mu.Unlock()
	for _, at := range []float64{110, 125, 185, 200} {
		ms := start.Add(time.Duration(at * float64(time.Second))).UnixMilli()
		if !slices.ContainsFunc(silences, func(r [2]int64) bool { return r[0] <= ms && ms <= r[1] }) {
			t.Errorf("%v 秒の無音が見つからない: %v", at, sinceStart(silences, start))
		}
	}
}

// TestLiveRangesBound は、長さの違う同じ CM（30 秒の CM の前半が 15 秒の CM）を、一致が途切れたところで区切ることを確かめる
func TestLiveRangesBound(t *testing.T) {
	hits := []liveHit{{id: "long", start: 10_000, first: 10_100, last: 24_800, votes: 300}}
	covered := [][2]int64{{0, 60_000}}
	got := liveRanges(hits, map[string]float64{"long": 30}, liveCovered{audio: covered}, 0)
	if len(got) != 1 || got[0] != [2]int64{10_000, 24_800} {
		t.Errorf("聞いた先で一致が途切れた: %v", got)
	}
	// 先をまだ聞いていなければ（いま受信しているところ）、CM の長さだけ出す
	got = liveRanges(hits, map[string]float64{"long": 30}, liveCovered{audio: [][2]int64{{0, 25_000}}}, 0)
	if len(got) != 1 || got[0] != [2]int64{10_000, 40_000} {
		t.Errorf("先をまだ聞いていない: %v", got)
	}
	// たまたまそろった短い一致は使わない
	got = liveRanges([]liveHit{{id: "long", start: 10_000, first: 10_100, last: 10_500, votes: 25}}, map[string]float64{"long": 30}, liveCovered{audio: covered}, 0)
	if len(got) != 0 {
		t.Errorf("短い一致: %v", got)
	}
}

func sinceStart(rs [][2]int64, start time.Time) [][2]float64 {
	out := make([][2]float64, len(rs))
	for i, r := range rs {
		out[i] = [2]float64{float64(r[0]-start.UnixMilli()) / 1000, float64(r[1]-start.UnixMilli()) / 1000}
	}
	return out
}

// nearRanges は区間が want（start からの秒）と 1 秒以内で同じか（集めた CM の端は前後の無音の分だけずれる）
func nearRanges(rs [][2]int64, start time.Time, want [][2]float64) bool {
	got := sinceStart(rs, start)
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if math.Abs(got[i][0]-want[i][0]) > 1 || math.Abs(got[i][1]-want[i][1]) > 1 {
			return false
		}
	}
	return true
}

func segName(seq int64) string { return strconv.FormatInt(seq, 10) + ".ts" }

func TestLiveChunks(t *testing.T) {
	base := time.UnixMilli(1_000_000)
	var segs []Segment
	// 28〜33 番。30 番で区切り、33 番は 5 秒あいているのでつながらない
	for i, seq := range []int64{28, 29, 30, 31, 32} {
		segs = append(segs, Segment{Name: segName(seq), Start: base.Add(time.Duration(i*2) * time.Second), Duration: 2})
	}
	segs = append(segs, Segment{Name: segName(33), Start: base.Add(15 * time.Second), Duration: 2})
	var got [][]string
	for _, g := range liveChunks(segs) {
		var names []string
		for _, s := range g {
			names = append(names, s.Name)
		}
		got = append(got, names)
	}
	want := [][]string{{"28.ts", "29.ts"}, {"30.ts", "31.ts", "32.ts"}, {"33.ts"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// growingSegments は、テストの途中でセグメントを足したり、古いものを消したりできる LiveSegments
type growingSegments struct {
	mu   sync.Mutex
	segs []Segment
}

func (g *growingSegments) Window(_ string, from, to time.Time) []Segment {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []Segment
	for _, s := range g.segs {
		if s.End().After(from) && s.Start.Before(to) {
			out = append(out, s)
		}
	}
	return out
}

func (g *growingSegments) SegmentPath(_, name string) (string, bool) { return "/seg/" + name, true }

// countingAudio は音を読んだ回数を数え、無音を返す
type countingAudio struct{ n atomic.Int32 }

func (c *countingAudio) SegmentsAudio(_ context.Context, _ []string, _, seconds float64) ([]int16, error) {
	c.n.Add(1)
	return make([]int16, int(seconds*cmprint.SampleRate)), nil
}

// TestLiveDetectorEdgeAndWindowShift は、受信しているまとまりが伸びたら前の結果を出したまま作り直し、
// 巻き戻せる範囲の端で古いセグメントが消えてまとまりの先頭がずれても作り直さないことを確かめる
func TestLiveDetectorEdgeAndWindowShift(t *testing.T) {
	base := time.Now().Add(-time.Hour).Truncate(time.Second)
	win := &growingSegments{}
	add := func(seq int64) {
		win.mu.Lock()
		defer win.mu.Unlock()
		win.segs = append(win.segs, Segment{Name: segName(seq), Start: base.Add(time.Duration(seq*2) * time.Second), Duration: 2})
	}
	for i := range int64(35) {
		add(i)
	}
	lib, err := Open(t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	audio := &countingAudio{}
	d := NewLiveDetector(lib, win, audio, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go d.Run(ctx)
	get := func(from time.Time) LiveCM { return d.Get("k", from, base.Add(time.Hour), LiveFilter{}) }
	settle := func() {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for get(base).Pending {
			if time.Now().After(deadline) {
				t.Fatal("指紋にし終えません")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	waitRuns := func(want int32) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for audio.n.Load() < want && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(50 * time.Millisecond)
		if n := audio.n.Load(); n != want {
			t.Fatalf("音を読んだ回数 %d、%d のはず", n, want)
		}
	}

	settle()
	waitRuns(2) // 0〜29 番と 30〜34 番

	// 古いセグメントが消えて 0〜29 番のまとまりが 3 番から始まる: 前の指紋を使う
	win.mu.Lock()
	win.segs = win.segs[3:]
	win.mu.Unlock()
	if get(base.Add(6 * time.Second)).Pending {
		t.Fatal("先頭がずれても照らし合わせ中にしない")
	}
	waitRuns(2)

	// 1 本伸びたら作り直す（待たせはしない）
	add(35)
	if got := get(base); got.Pending || len(got.Covered) != 1 {
		t.Fatalf("作り直す間も、前の結果を出して待たせない: %+v", got)
	}
	waitRuns(3)
}

// TestMergeMs は、まとまりの区間が時刻の丸めで 1 ミリ秒離れていてもつなげ、liveGap より離れていればつなげないことを確かめる
func TestMergeMs(t *testing.T) {
	got := mergeMs([][2]int64{{60_061, 120_120}, {0, 60_060}, {120_121, 130_000}, {140_000, 150_000}})
	if want := [][2]int64{{0, 130_000}, {140_000, 150_000}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	// CM の終わりまで聞いた区間が、まとまりの切れ目で分かれていても、一致が途切れたところで区切る
	hits := []liveHit{{id: "long", start: 50_000, first: 50_100, last: 64_800, votes: 300}}
	covered := mergeMs([][2]int64{{0, 60_060}, {60_061, 120_120}})
	if got := liveRanges(hits, map[string]float64{"long": 30}, liveCovered{audio: covered}, 0); !reflect.DeepEqual(got, [][2]int64{{50_000, 64_800}}) {
		t.Errorf("まとまりをまたいだ区切り: %v", got)
	}
}

// TestLivePendingWithFailedChunk は、まだ指紋にしていないまとまりのあとに、失敗して試し直すのを待っているまとまりがあっても、
// Pending のままにすることを確かめる
func TestLivePendingWithFailedChunk(t *testing.T) {
	lib, err := Open(t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	const key = "live:1:720p:main"
	start := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)
	now := start.Add(2 * time.Minute)
	// Run は動かさないので、頼んだ指紋はできないまま
	d := NewLiveDetector(lib, fakeLiveSegments{30, start, 120}, nil, slog.New(slog.DiscardHandler))
	d.now = func() time.Time { return now }
	// 2 つ目のまとまり（60〜120 秒）は、いま失敗したところ
	d.chunks[key] = map[int64]*liveChunk{liveChunkSegments: {count: liveChunkSegments, to: now.UnixMilli(), failedAt: now}}
	if got := d.Get(key, start, now, LiveFilter{UseUnjudged: true, MinPrograms: 1}); !got.Pending {
		t.Error("1 つ目のまとまりをまだ照らし合わせていないのに、Pending が false")
	}
}
