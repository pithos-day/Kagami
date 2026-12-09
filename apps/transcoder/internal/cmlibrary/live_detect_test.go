package cmlibrary

import (
	"context"
	"log/slog"
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/cmprint"
	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
)

// fakeLiveSegments は録画（videoFileID）を、放送時刻 start から 2 秒ずつのセグメント（番号.ts）にしたもの。
// セグメントのパスは fakeSegmentMedia が読める「録画の番号-セグメントの番号.ts」
type fakeLiveSegments struct {
	videoFileID int64
	start       time.Time
	seconds     float64
}

func (f fakeLiveSegments) Window(_ string, from, to time.Time) []timeshift.Segment {
	var out []timeshift.Segment
	for i := range int(f.seconds / liveSegment) {
		s := timeshift.Segment{Name: strconv.Itoa(i) + ".ts", Start: f.start.Add(time.Duration(float64(i) * liveSegment * float64(time.Second))), Duration: liveSegment}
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
}

// TestLiveRangesBound は、長さの違う同じ CM（30 秒の CM の前半が 15 秒の CM）を、一致が途切れたところで区切ることを確かめる
func TestLiveRangesBound(t *testing.T) {
	hits := []liveHit{{id: "long", start: 10_000, first: 10_100, last: 24_800, votes: 300}}
	covered := [][2]int64{{0, 60_000}}
	got := liveRanges(hits, map[string]float64{"long": 30}, covered, 0, 60_000)
	if len(got) != 1 || got[0] != [2]int64{10_000, 24_800} {
		t.Errorf("聞いた先で一致が途切れた: %v", got)
	}
	// 先をまだ聞いていなければ（いま受信しているところ）、CM の長さだけ出す
	got = liveRanges(hits, map[string]float64{"long": 30}, [][2]int64{{0, 25_000}}, 0, 60_000)
	if len(got) != 1 || got[0] != [2]int64{10_000, 40_000} {
		t.Errorf("先をまだ聞いていない: %v", got)
	}
	// たまたまそろった短い一致は使わない
	got = liveRanges([]liveHit{{id: "long", start: 10_000, first: 10_100, last: 10_500, votes: 25}}, map[string]float64{"long": 30}, covered, 0, 60_000)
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
