package cmlibrary

import (
	"context"
	"encoding/binary"
	"io"
	"log/slog"
	"math"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/cmprint"
	"github.com/pithos-day/kagami/apps/transcoder/internal/cmvprint"
)

// TestLivePrintsAudio は、変換から受け取った音（時刻なし）の時刻をコマに合わせて決め、セグメントを待たずに CM を見つけ、
// 照らし合わせた区間（と、変換が続いている間はその先）のセグメントの音をデコードしないことを確かめる
func TestLivePrintsAudio(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	lib, clips := newVideoLibrary(t, ctx, 1)
	// 音の指紋だけの CM（映像の指紋では見つからない）
	cm := sound(201, 15)
	lib.mu.Lock()
	lib.addLocked(Entry{ID: newID(), Duration: 15, PrintVersion: cmprint.Version, Programs: []string{"番組"}}, cmprint.FromPCM(toPCM(cm)))
	lib.mu.Unlock()

	start := time.Date(2026, 12, 16, 20, 0, 0, 0, time.UTC)
	at := func(s float64) time.Time { return start.Add(time.Duration(s * float64(time.Second))) }
	clock := &fakeClock{t: start}
	video := fakeVideo{clips: clips}
	d := NewLiveDetector(lib, writtenSegments{start, clock.now}, &countingAudio{}, slog.New(slog.DiscardHandler))
	d.UseVideo(video)
	d.now = clock.now
	d.waitPrints = true
	const key = "live:1:720p:main"
	all := LiveFilter{UseUnjudged: true, MinPrograms: 1}

	// 変換のコマと音は、最初のセグメントより 0.7 秒前から始まる。CM は 20〜35 秒に流れる
	live := toPCM(append(append(sound(300, 20.7), cm...), sound(301, 20)...))
	fr, fw := io.Pipe()
	ar, aw := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		d.LivePrints(key, fr, ar)
	}()
	block := make([]byte, 2*cmprint.SampleRate/cmvprint.LiveFPS)
	for n := 0; ; n++ {
		s := float64(n-7) / cmvprint.LiveFPS
		if s > 27 {
			break
		}
		clock.set(at(s + 0.05))
		if _, err := fw.Write(video.liveFrame(s)); err != nil {
			t.Fatal(err)
		}
		for i := range len(block) / 2 {
			binary.LittleEndian.PutUint16(block[2*i:], uint16(live[n*len(block)/2+i]))
		}
		if _, err := aw.Write(block); err != nil {
			t.Fatal(err)
		}
	}

	// 変換が続いている間: 書き終えたセグメント（26 秒まで）を待たずに CM が分かり、セグメントの音はデコードしない
	var got LiveCM
	deadline := time.Now().Add(5 * time.Second)
	for {
		got = d.Get(key, at(0), at(27), all)
		if len(got.Ranges) > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if r := sinceStart(got.Ranges, start); len(r) != 1 || math.Abs(r[0][0]-20) > 0.15 || math.Abs(r[0][1]-35) > 0.15 {
		t.Errorf("CM の区間: %v、[20 35] のはず", r)
	}
	if c := sinceStart(got.Covered, start); got.Pending || len(c) != 1 || c[0][0] > 0 || c[0][1] < 25 {
		t.Errorf("照らし合わせた区間: %v（Pending %v）", c, got.Pending)
	}
	d.mu.Lock()
	queued := len(d.queue)
	d.mu.Unlock()
	if queued != 0 {
		t.Errorf("セグメントの音を %d まとまりデコードしようとしている", queued)
	}

	// 変換が終わったら、音を受け取っていない先のセグメント（12 番、24〜26 秒）だけをデコードする
	fw.Close()
	aw.Close()
	<-done
	got = d.Get(key, at(0), at(27), all)
	d.mu.Lock()
	jobs := append([]liveJob(nil), d.queue...)
	d.mu.Unlock()
	if !got.Pending || len(jobs) != 1 || jobs[0].first != 12 || jobs[0].count != 1 || len(jobs[0].segs) != 2 {
		t.Errorf("変換が終わったあとにデコードするまとまり: %+v（Pending %v）", jobs, got.Pending)
	}
}

func toPCM(x []float64) []int16 {
	out := make([]int16, len(x))
	for i, v := range x {
		out[i] = int16(v * 32767)
	}
	return out
}
