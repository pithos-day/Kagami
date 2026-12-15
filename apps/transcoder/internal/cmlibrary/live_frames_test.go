package cmlibrary

import (
	"context"
	"io"
	"log/slog"
	"math"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/cmvprint"
	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
)

// writtenSegments は、いま（now）までに書き終えた 2 秒ずつのセグメント
type writtenSegments struct {
	start time.Time
	now   func() time.Time
}

func (g writtenSegments) Window(_ string, from, to time.Time) []timeshift.Segment {
	var out []timeshift.Segment
	for i := 0; ; i++ {
		s := timeshift.Segment{Name: strconv.Itoa(i) + ".ts", Start: g.start.Add(time.Duration(float64(i) * liveSegment * float64(time.Second))), Duration: liveSegment}
		if s.End().After(g.now()) {
			return out
		}
		if s.End().After(from) && s.Start.Before(to) {
			out = append(out, s)
		}
	}
}

func (writtenSegments) SegmentPath(_, name string) (string, bool) { return "/seg/" + name, true }

// fakeClock はテストで進める時計
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time  { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) set(t time.Time) { c.mu.Lock(); c.t = t; c.mu.Unlock() }

// TestLiveFrames は、変換から受け取ったコマ（時刻なし）の時刻をセグメントに合わせ、セグメントを待たずに CM を見つけることを確かめる
func TestLiveFrames(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	lib, clips := newVideoLibrary(t, ctx, 1, 2)
	video := fakeVideo{clips: clips, live: []videoCM{{1, 10.75, 15}, {2, 25.75, 15}}}
	start := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	at := func(s float64) time.Time { return start.Add(time.Duration(s * float64(time.Second))) }
	clock := &fakeClock{t: start}
	d := NewLiveDetector(lib, writtenSegments{start, clock.now}, noAudio{}, slog.New(slog.DiscardHandler))
	d.UseVideo(video)
	d.now = clock.now
	const key = "live:1:720p:main"
	changed := d.Changed()

	// 変換のコマは、最初のセグメントより 0.7 秒前から始まる（セグメントの先頭とずれる）。
	// 次の CM（25.75 秒から）の 26 秒のコマまで受け取ったところで、まだ書き終えたセグメントは 24 秒まで
	r, w := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		d.LiveFrames(key, r)
	}()
	for n := 0; ; n++ {
		s := float64(n-7) / cmvprint.LiveFPS
		if s > 26 {
			break
		}
		clock.set(at(s + 0.05))
		if _, err := w.Write(video.liveFrame(s)); err != nil {
			t.Fatal(err)
		}
		// 指紋にするのが追いつかずにコマを捨てないよう、少し待つ
		time.Sleep(200 * time.Microsecond)
	}
	w.Close()
	<-done
	select {
	case <-changed:
	default:
		t.Error("CM が見つかったのに Changed が閉じていない")
	}

	got := d.Get(key, at(0), at(26), LiveFilter{UseUnjudged: true, MinPrograms: 1})
	// 2 本目の CM は、最初のコマで CM の長さの分まで（セグメントを指紋にしていない）
	want := [][2]float64{{10.75, 40.75}}
	if r := sinceStart(got.Ranges, start); len(r) != 1 || math.Abs(r[0][0]-want[0][0]) > 0.15 || math.Abs(r[0][1]-want[0][1]) > 0.15 {
		t.Errorf("CM の区間: %v、%v のはず", r, want)
	}
	if c := sinceStart(got.Covered, start); len(c) != 1 || c[0][0] > 0 || c[0][1] < 26 {
		t.Errorf("照らし合わせた区間: %v", c)
	}
	// コマで照らし合わせた区間のセグメントは、指紋にしない
	d.mu.Lock()
	queued := len(d.vqueue)
	d.mu.Unlock()
	if queued != 0 {
		t.Errorf("セグメントを %d 本指紋にしようとしている", queued)
	}
}

// TestAlignFrames は、止まった絵のように並べ方が 1 つに決まらなければ合わせないことを確かめる
func TestAlignFrames(t *testing.T) {
	hashes := func(seeds ...uint64) []frameHash {
		var out []frameHash
		for _, s := range seeds {
			h, ok := cmvprint.FromGray(videoFrame(s, 0))
			out = append(out, frameHash{hash: h, ok: ok})
		}
		return out
	}
	var seeds []uint64
	for i := range 60 {
		seeds = append(seeds, uint64(100+i))
	}
	buf := hashes(seeds...)
	if j, ok := alignFrames(buf, hashes(seeds[23:43]...)); !ok || j != 23 {
		t.Errorf("動いている絵: %d %v、23 のはず", j, ok)
	}
	still := make([]uint64, 60)
	for i := range still {
		still[i] = 7
	}
	if _, ok := alignFrames(hashes(still...), hashes(still[:20]...)); ok {
		t.Error("止まった絵で合わせた")
	}
	// 違う映像のセグメントとは合わせない
	if _, ok := alignFrames(buf, hashes(seeds[23:43]...)[:0]); ok {
		t.Error("空のセグメントで合わせた")
	}
	other := make([]uint64, 20)
	for i := range other {
		other[i] = uint64(900 + i)
	}
	if _, ok := alignFrames(buf, hashes(other...)); ok {
		t.Error("違う映像で合わせた")
	}
}
