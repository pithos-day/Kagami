package cmlibrary

import (
	"context"
	"encoding/binary"
	"io"
	"log/slog"
	"math"
	"reflect"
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

	// 変換のコマと音は、最初のセグメントより 0.7 秒前から始まる。CM は 20〜35 秒に流れる。
	// 55〜70 秒には、まだ集めていない CM が流れる
	cm2 := sound(202, 15)
	var x []float64
	for _, part := range [][]float64{sound(300, 20.7), cm, sound(301, 20), cm2, sound(302, 15)} {
		x = append(x, part...)
	}
	live := toPCM(x)
	fr, fw := io.Pipe()
	ar, aw := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		d.LivePrints(key, fr, ar)
	}()
	block := make([]byte, 2*cmprint.SampleRate/cmvprint.LiveFPS)
	n := 0
	feed := func(until float64) {
		t.Helper()
		for ; float64(n-7)/cmvprint.LiveFPS <= until; n++ {
			s := float64(n-7) / cmvprint.LiveFPS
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
	}
	queued := func() []liveJob {
		d.mu.Lock()
		defer d.mu.Unlock()
		return append([]liveJob(nil), d.queue...)
	}
	feed(27)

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
	if q := queued(); len(q) != 0 {
		t.Errorf("セグメントの音を %d まとまりデコードしようとしている", len(q))
	}

	// 1 分ごとに照らし合わせる区間を分けても、つながって見える。あとで集めた CM も、受け取った音で照らし合わせ直して見つける
	// （そのあとに届いた音を数え足しても、前の音の票を数え直す）
	feed(75)
	lib.mu.Lock()
	lib.addLocked(Entry{ID: newID(), Duration: 15, PrintVersion: cmprint.Version, Programs: []string{"番組"}}, cmprint.FromPCM(toPCM(cm2)))
	lib.mu.Unlock()
	feed(77)
	got = d.Get(key, at(0), at(77), all)
	if r := sinceStart(got.Ranges, start); !nearRanges(got.Ranges, start, [][2]float64{{20, 35}, {55, 70}}) {
		t.Errorf("CM の区間: %v、[[20 35] [55 70]] のはず", r)
	}
	d.mu.Lock()
	pieces := len(d.directAudio[key])
	d.mu.Unlock()
	if c := sinceStart(got.Covered, start); got.Pending || len(c) != 1 || c[0][0] > 0 || c[0][1] < 75 || pieces < 2 {
		t.Errorf("照らし合わせた区間: %v（Pending %v、区間 %d 個）", c, got.Pending, pieces)
	}
	if q := queued(); len(q) != 0 {
		t.Errorf("セグメントの音を %d まとまりデコードしようとしている", len(q))
	}

	// 変換が終わったら、音を受け取っていない先のセグメント（37 番、74〜76 秒）だけをデコードする
	fw.Close()
	aw.Close()
	<-done
	got = d.Get(key, at(0), at(77), all)
	jobs := queued()
	if !got.Pending || len(jobs) != 1 || jobs[0].first != 37 || jobs[0].count != 1 || len(jobs[0].segs) != 2 {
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

// TestLiveSilenceBound は、一致が途切れたところで区間を区切るのを、CM の切れ目の無音で決めることを確かめる。
// 同じ CM を編集し直したもの（途中の数秒だけ違う音で、無音はない）は CM の途中で区切らず、
// 長さの違う同じ CM（30 秒の CM の前半の 15 秒）は、切れ目の無音で区切る。無音がなければ、長く聞いてから区切る
func TestLiveSilenceBound(t *testing.T) {
	cm := sound(401, 30)
	sec := func(x []float64, a, b float64) []float64 {
		return x[int(a*cmprint.SampleRate):int(b*cmprint.SampleRate)]
	}
	silence := make([]float64, int(0.8*cmprint.SampleRate))
	cases := []struct {
		name  string
		parts [][]float64
		// want は区間の終わり（秒）。notBefore より前は CM の長さの分まで出し、by にはもう区切っている
		want, notBefore, by float64
	}{
		{"編集し直した CM", [][]float64{sound(410, 10), sec(cm, 0, 13), sound(411, 5), sec(cm, 18, 30), silence, sound(412, 20)}, 40, 0, 0},
		// 一致が途切れた先を 3 秒（liveBoundSlack）聞いたら区切る
		{"前半の 15 秒（無音あり）", [][]float64{sound(410, 10), sec(cm, 0, 15), silence, sound(412, 30)}, 25, 28, 31},
		// 一致が途切れた先を 8 秒（liveBoundFallback）聞くまで区切らない
		{"前半の 15 秒（無音なし）", [][]float64{sound(410, 10), sec(cm, 0, 15), sound(412, 30)}, 25, 33, 36},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lib, err := Open(t.TempDir(), slog.New(slog.DiscardHandler))
			if err != nil {
				t.Fatal(err)
			}
			lib.mu.Lock()
			lib.addLocked(Entry{ID: newID(), Duration: 30, PrintVersion: cmprint.Version, Programs: []string{"番組"}}, cmprint.FromPCM(toPCM(cm)))
			lib.mu.Unlock()
			start := time.Date(2026, 12, 16, 20, 0, 0, 0, time.UTC)
			now := start
			d := NewLiveDetector(lib, writtenSegments{start, func() time.Time { return start }}, noAudio{}, slog.New(slog.DiscardHandler))
			d.now = func() time.Time { return now }
			s := &frameStream{key: "k", aligned: true, zero: start.UnixMilli()}
			var x []float64
			for _, p := range c.parts {
				x = append(x, p...)
			}
			live := toPCM(x)
			for n := 0; (n+1)*audioBlock <= len(live); n++ {
				now = start.Add(time.Duration(n+1) * 100 * time.Millisecond)
				d.addAudio(s, rawAudio{n: int64(n * audioBlock), pcm: live[n*audioBlock : (n+1)*audioBlock]})
				el := now.Sub(start).Seconds()
				if n%5 != 4 || el < 15 {
					continue
				}
				r := sinceStart(d.Get("k", start, now, LiveFilter{UseUnjudged: true, MinPrograms: 1}).Ranges, start)
				if len(r) != 1 || math.Abs(r[0][0]-10) > 0.2 {
					t.Fatalf("%.1f 秒: CM の区間 %v", el, r)
				}
				if el < c.notBefore && r[0][1] < 39.8 {
					t.Errorf("%.1f 秒: まだ区切らないはずが %v", el, r)
				}
				if el >= c.by && math.Abs(r[0][1]-c.want) > 0.8 {
					t.Errorf("%.1f 秒: 区間の終わり %v、%v 秒のはず", el, r, c.want)
				}
			}
		})
	}
}

// TestSilenceDetector は、0.2 秒以上続く無音を、続いたときと終わったときに知らせることを確かめる
func TestSilenceDetector(t *testing.T) {
	loud := toPCM(sound(1, 0.1))
	quiet := make([]int16, audioBlock)
	var sd silenceDetector
	var got [][2]int64
	for i, b := range [][]int16{loud, quiet, loud, quiet, quiet, quiet, loud} {
		if r, ok := sd.add(int64(i*audioBlock), b); ok {
			got = append(got, r)
		}
	}
	want := [][2]int64{{3 * audioBlock, 5 * audioBlock}, {3 * audioBlock, 6 * audioBlock}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("無音: %v、%v のはず", got, want)
	}
}
