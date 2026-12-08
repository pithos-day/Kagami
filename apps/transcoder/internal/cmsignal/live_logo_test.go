package cmsignal

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
)

// TestLiveLogo は、まとまりのコマを残し、使えるコマが liveLogoMinFrames に届いたら区切りごとにロゴの型を作って、
// まとまりごとの度合いを返すことを確かめる
func TestLiveLogo(t *testing.T) {
	got, base, logo := runLiveLogo(t, nil, nil, nil, 360)
	checkLogo(t, got, base, logo, 0, 360)
}

// testPrograms は end 秒までの番組のあとに、6 分までに型を作るコマが足りない番組
func testPrograms(base time.Time, end int64) [][2]int64 {
	b := base.UnixMilli()
	return [][2]int64{{b - time.Hour.Milliseconds(), b + end*1000}, {b + end*1000, b + time.Hour.Milliseconds()}}
}

// TestLiveLogoProgramsLater は、はじめ番組表が取れず番組で区切らずに度合いを出しても、
// あとで取れたら番組ごとに度合いを出し直し、番組の時間が変わったら（延長など）また出し直すことを確かめる
func TestLiveLogoProgramsLater(t *testing.T) {
	// end は 1 つ目の番組の終わり（秒）。0 なら番組表が取れない
	var end atomic.Int64
	var offset atomic.Int64
	programs := func(base time.Time) ProgramSource {
		return func(context.Context, int64, time.Time) ([][2]int64, error) {
			if end.Load() == 0 {
				return nil, errors.New("つながらない")
			}
			return testPrograms(base, end.Load()), nil
		}
	}
	setup := func(l *Live) {
		l.now = func() time.Time { return time.Now().Add(time.Duration(offset.Load())) }
	}
	// 度合いがそろうたびに、1 つ目の番組の終わりを 330 秒、300 秒にして、取り直す時刻まで時計を進める
	ends := []int64{330, 300}
	between := func() {
		end.Store(ends[0])
		ends = ends[1:]
		offset.Add(int64(liveProgramsRefresh))
	}
	got, base, logo := runLiveLogo(t, programs, setup, between, 360, 330, 300)
	checkLogo(t, got, base, logo, 0, 300)
}

// TestRefreshProgramsKeepsLast は、番組表が取れなくなっても前の番組表を使うことを確かめる
func TestRefreshProgramsKeepsLast(t *testing.T) {
	now := time.Now()
	fail := false
	want := [][2]int64{{1, 2}}
	l := NewLive(fakeWindow{}, nil, func(context.Context, int64, time.Time) ([][2]int64, error) {
		if fail {
			return nil, errors.New("つながらない")
		}
		return want, nil
	}, "", nil, NewGate(1), slog.New(slog.DiscardHandler))
	l.now = func() time.Time { return now }
	l.channels["k"] = 300003
	l.refreshPrograms(context.Background(), "k")
	fail = true
	now = now.Add(liveProgramsRefresh)
	l.refreshPrograms(context.Background(), "k")
	if got := l.programsLocked("k"); !slices.Equal(got, want) {
		t.Errorf("番組表が %v、%v のはず", got, want)
	}
	if next := l.programs[300003].next; !next.Equal(now.Add(liveProgramsRetry)) {
		t.Errorf("取り直すのが %v、%v のはず", next.Sub(now), liveProgramsRetry)
	}
}

func TestMergePrograms(t *testing.T) {
	old := [][2]int64{{0, 10}, {10, 20}, {20, 30}, {30, 40}}
	// 20〜30 は終わって番組表から消え、30〜40 は 30〜45 に延びた。0〜10 は覚えておく時間より前に終わった
	got := mergePrograms(old, [][2]int64{{30, 45}, {45, 60}}, 10)
	want := [][2]int64{{10, 20}, {20, 30}, {30, 45}, {45, 60}}
	if !slices.Equal(got, want) {
		t.Errorf("%v、%v のはず", got, want)
	}
}

// TestLiveLogoPrograms は、番組ごとに型を作り、コマの足りない番組は見分けない（前の番組の型を使わない）ことを確かめる
func TestLiveLogoPrograms(t *testing.T) {
	programs := func(base time.Time) ProgramSource {
		return func(_ context.Context, channelID int64, _ time.Time) ([][2]int64, error) {
			if channelID != 300003 {
				t.Errorf("チャンネル %d の番組表を取った", channelID)
			}
			return testPrograms(base, 330), nil
		}
	}
	got, base, logo := runLiveLogo(t, programs, nil, nil, 330)
	checkLogo(t, got, base, logo, 0, 330)
}

// runLiveLogo は 6 分のライブを解析し、度合いが wants の秒数分そろうのを順に待つ。
// setup は解析を始める前に、between は wants の間に呼ぶ
func runLiveLogo(t *testing.T, programs func(base time.Time) ProgramSource, setup func(*Live), between func(), wants ...int) (LiveSignals, time.Time, []bool) {
	t.Helper()
	// 6 分（6 つのまとまり）。区切りの途中から始まらないよう、区切りの頭にそろえる
	base := time.Now().Add(-time.Hour).Truncate(liveLogoBlock)
	var segs []timeshift.Segment
	for i := range int64(180) {
		segs = append(segs, timeshift.Segment{Name: name(i), Start: base.Add(time.Duration(i*2) * time.Second), Duration: 2})
	}
	// 毎分 40〜50 秒が CM（ロゴが消える）
	logo := make([]bool, 400)
	for i := range logo {
		logo[i] = i%60 < 40 || i%60 >= 50
	}
	all := logoFrames(logo)
	run := func(_ context.Context, input []string, opts Options) (Signals, error) {
		if !opts.Corners {
			t.Error("コマを残すところがあれば、隅を見る")
		}
		// 入力の 1 つ目のセグメントの番号から、そのセグメントの時刻のコマを返す
		var first int64
		for _, c := range input[1][len("concat:/seg/"):] {
			if c < '0' || c > '9' {
				break
			}
			first = first*10 + int64(c-'0')
		}
		n := 60
		if first%chunkSegments != 0 {
			n = 62
		}
		start := int(first * 2)
		return Signals{Silences: [][2]float64{}, Cuts: []float64{}, Corners: all[start : start+n]}, nil
	}
	store, _ := NewWatermarkStore("", nil, slog.New(slog.DiscardHandler))
	var source ProgramSource
	if programs != nil {
		source = programs(base)
	}
	l := NewLive(fakeWindow{segs}, run, source, t.TempDir(), store, NewGate(1), slog.New(slog.DiscardHandler))
	if setup != nil {
		setup(l)
	}
	from, to := base, base.Add(6*time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go l.Run(ctx)
	var got LiveSignals
	for i, want := range wants {
		if i > 0 {
			between()
		}
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			got = l.Get("k", 300003, from, to)
			n := 0
			for _, s := range got.Logo {
				n += len(s.Scores)
			}
			if !got.Pending && n == want {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	return got, base, logo
}

// checkLogo は度合いが from〜to 秒のすべての秒にあり、ロゴの有無に合うことを確かめる
func checkLogo(t *testing.T, got LiveSignals, base time.Time, logo []bool, from, to int) {
	t.Helper()
	n := 0
	for _, s := range got.Logo {
		for i, v := range s.Scores {
			sec := int((s.From-base.UnixMilli())/1000) + i
			if sec < from || sec >= to {
				t.Errorf("%d 秒に度合いがある", sec)
			} else if logo[sec] && v < 0.5 || !logo[sec] && v > 0.2 {
				t.Errorf("%d 秒: %.2f（ロゴ %v）", sec, v, logo[sec])
			}
			n++
		}
	}
	if n != to-from {
		t.Fatalf("度合いが %d 秒分、%d 秒分のはず: %+v", n, to-from, got.Logo)
	}
}
