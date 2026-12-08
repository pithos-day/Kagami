package cmsignal

import (
	"context"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
)

func TestParse(t *testing.T) {
	stderr := strings.Join([]string{
		"Input #0, mpegts, from 'x':",
		"  Duration: 00:40:06.00, start: 22255.554289, bitrate: 16442 kb/s",
		"[Parsed_showinfo_2 @ 0x7f] n:   0 pts: 141252 pts_time:1.56947 duration:   3003",
		"[silencedetect @ 0x7f] silence_start: 5.69",
		"[silencedetect @ 0x7f] silence_end: 6.61 | silence_duration: 0.92",
		"[Parsed_showinfo_2 @ 0x7f] n:   1 pts: 366486 pts_time:4.07197 duration:   3003",
		// 終わりのない無音（ファイルの最後）は使わない
		"[silencedetect @ 0x7f] silence_start: 2405.53",
	}, "\n")
	got, err := Parse(strings.NewReader(stderr))
	if err != nil {
		t.Fatal(err)
	}
	want := Signals{Silences: [][2]float64{{5.69, 6.61}}, Cuts: []float64{1.569, 4.072}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

// TestAnalyzerFindsSilenceAndCut は ffmpeg で、音のある赤い 5 秒・無音の 1 秒・音のある青い 5 秒の TS を作って解析する
func TestAnalyzerFindsSilenceAndCut(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg がありません")
	}
	ts := filepath.Join(t.TempDir(), "in.ts")
	out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin",
		"-f", "lavfi", "-i", "color=red:s=320x180:r=30:d=6",
		"-f", "lavfi", "-i", "color=blue:s=320x180:r=30:d=5",
		"-f", "lavfi", "-i", "sine=f=440:d=5",
		"-f", "lavfi", "-i", "anullsrc=r=48000:cl=mono:d=1",
		"-f", "lavfi", "-i", "sine=f=440:d=5",
		"-filter_complex", "[0][1]concat=n=2:v=1:a=0[v];[2][3][4]concat=n=3:v=0:a=1[a]",
		"-map", "[v]", "-map", "[a]", "-c:v", "mpeg2video", "-g", "15", "-c:a", "aac", "-f", "mpegts", ts).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	s, err := Analyzer{FFmpeg: ffmpeg}.Run(context.Background(), []string{"-i", ts}, Options{KeyframesOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Silences) != 1 || math.Abs(s.Silences[0][0]-5) > 0.2 || math.Abs(s.Silences[0][1]-6) > 0.2 {
		t.Fatalf("無音 %v、5〜6 秒のはず", s.Silences)
	}
	if len(s.Cuts) != 1 || math.Abs(s.Cuts[0]-6) > 0.6 {
		t.Fatalf("シーンチェンジ %v、6 秒のはず", s.Cuts)
	}
}

type fakeWindow struct {
	segs []timeshift.Segment
}

func (f fakeWindow) Window(_ string, from, to time.Time) []timeshift.Segment {
	var out []timeshift.Segment
	for _, s := range f.segs {
		if s.End().After(from) && s.Start.Before(to) {
			out = append(out, s)
		}
	}
	return out
}

func (f fakeWindow) SegmentPath(_, name string) (string, bool) { return "/seg/" + name, true }

func TestChunks(t *testing.T) {
	base := time.UnixMilli(1_000_000)
	var segs []timeshift.Segment
	// 28〜33 番。30 番で区切り、33 番は 5 秒あいているのでつながらない
	for i, seq := range []int64{28, 29, 30, 31, 32} {
		segs = append(segs, timeshift.Segment{Name: name(seq), Start: base.Add(time.Duration(i*2) * time.Second), Duration: 2})
	}
	segs = append(segs, timeshift.Segment{Name: name(33), Start: base.Add(15 * time.Second), Duration: 2})
	var got [][]string
	for _, g := range chunks(segs) {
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

func name(seq int64) string { return strconv.FormatInt(seq, 10) + ".ts" }

// TestLiveGet は、まとまりごとに解析を頼み、解析した無音を放送時刻にして返すことを確かめる
func TestLiveGet(t *testing.T) {
	// 覚えておく 3 時間より新しくする
	base := time.Now().Add(-time.Hour).Truncate(time.Second)
	var segs []timeshift.Segment
	for i := range int64(32) {
		segs = append(segs, timeshift.Segment{Name: name(i), Start: base.Add(time.Duration(i*2) * time.Second), Duration: 2})
	}
	var inputs []string
	run := func(_ context.Context, input []string, opts Options) (Signals, error) {
		if opts.KeyframesOnly || opts.Logo || opts.Corners {
			t.Error("ライブはすべてのコマをデコードし、コマを残すところがなければ隅は見ない")
		}
		inputs = append(inputs, input[1])
		// まとまりの先頭から 3 秒目に 1 秒の無音、5 秒目にシーンチェンジ
		return Signals{Silences: [][2]float64{{3, 4}}, Cuts: []float64{5}}, nil
	}
	l := NewLive(fakeWindow{segs}, run, nil, "", nil, NewGate(1), slog.New(slog.DiscardHandler))
	from, to := base, base.Add(64*time.Second)

	first := l.Get("k", 0, from, to)
	if !first.Pending || len(first.Silences) != 0 {
		t.Fatalf("最初は解析していない: %+v", first)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	var got LiveSignals
	for time.Now().Before(deadline) {
		if got = l.Get("k", 0, from, to); !got.Pending {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	if got.Pending {
		t.Fatalf("解析が終わらない: %+v", got)
	}
	// 0〜29 番と 30〜31 番（前の 29 番を足す）の 2 つ
	if len(inputs) != 2 || !strings.HasPrefix(inputs[1], "concat:/seg/0.ts|") || !strings.HasPrefix(inputs[0], "concat:/seg/29.ts|/seg/30.ts|/seg/31.ts") {
		t.Fatalf("解析した入力 %v", inputs)
	}
	ms := base.UnixMilli()
	// 2 つ目のまとまりは 29 番（58 秒）から解析するので、無音は 61〜62 秒
	wantSilences := [][2]int64{{ms + 3000, ms + 4000}, {ms + 61000, ms + 62000}}
	if !reflect.DeepEqual(got.Silences, wantSilences) {
		t.Fatalf("無音 %v, want %v", got.Silences, wantSilences)
	}
	if !reflect.DeepEqual(got.Cuts, []int64{ms + 5000, ms + 63000}) {
		t.Fatalf("シーンチェンジ %v", got.Cuts)
	}
	if !reflect.DeepEqual(got.Covered, [][2]int64{{ms, ms + 64000}}) {
		t.Fatalf("解析した区間 %v", got.Covered)
	}
}

func TestMergeRanges(t *testing.T) {
	got := mergeRanges([][2]int64{{5000, 6000}, {1000, 2000}, {1900, 3000}, {6030, 7000}})
	want := [][2]int64{{1000, 3000}, {5000, 7000}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

type fakeRecordedSource struct{ finished bool }

func (f fakeRecordedSource) Input(id int64) []string              { return []string{"-i", name(id)} }
func (f fakeRecordedSource) Finished(context.Context, int64) bool { return f.finished }

func TestRecordedGet(t *testing.T) {
	run := func(context.Context, []string, Options) (Signals, error) {
		return Signals{Silences: [][2]float64{{1, 2}}, Cuts: []float64{}}, nil
	}
	logger := slog.New(slog.DiscardHandler)
	if state, _, _ := NewRecorded(fakeRecordedSource{finished: false}, run, nil, NewGate(1), logger).Get(context.Background(), 1, 0, ""); state != Recording {
		t.Fatalf("録画中は解析しない: %s", state)
	}
	r := NewRecorded(fakeRecordedSource{finished: true}, run, nil, NewGate(1), logger)
	if state, _, _ := r.Get(context.Background(), 1, 0, ""); state != Pending {
		t.Fatalf("最初は解析中: %s", state)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		state, s, _ := r.Get(context.Background(), 1, 0, "")
		if state == Ready {
			if !reflect.DeepEqual(s.Silences, [][2]float64{{1, 2}}) {
				t.Fatalf("無音 %v", s.Silences)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("解析が終わらない")
}

// growingWindow は、テストの途中でセグメントを足したり、古いものを消したりできる Window
type growingWindow struct{ segs []timeshift.Segment }

func (g *growingWindow) Window(key string, from, to time.Time) []timeshift.Segment {
	return fakeWindow{g.segs}.Window(key, from, to)
}

func (g *growingWindow) SegmentPath(key, name string) (string, bool) {
	return fakeWindow{}.SegmentPath(key, name)
}

// settle は解析が終わるまで Get を呼び直す
func settle(t *testing.T, l *Live, from, to time.Time) LiveSignals {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if got := l.Get("k", 0, from, to); !got.Pending {
			return got
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("解析が終わらない")
	return LiveSignals{}
}

// TestLiveEdgeAndWindowShift は、受信しているまとまりが少し伸びただけでは解析し直さず、
// 巻き戻せる範囲の端で古いセグメントが消えてまとまりの先頭がずれても解析し直さないことを確かめる
func TestLiveEdgeAndWindowShift(t *testing.T) {
	base := time.Now().Add(-time.Hour).Truncate(time.Second)
	win := &growingWindow{}
	add := func(seq int64) {
		win.segs = append(win.segs, timeshift.Segment{Name: name(seq), Start: base.Add(time.Duration(seq*2) * time.Second), Duration: 2})
	}
	for i := range int64(35) {
		add(i)
	}
	var runs atomic.Int32
	run := func(context.Context, []string, Options) (Signals, error) {
		runs.Add(1)
		return Signals{Silences: [][2]float64{}, Cuts: []float64{}}, nil
	}
	l := NewLive(win, run, nil, "", nil, NewGate(1), slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go l.Run(ctx)

	from, to := base, base.Add(time.Hour)
	settle(t, l, from, to)
	if n := runs.Load(); n != 2 {
		t.Fatalf("0〜29 番と 30〜34 番を解析する: %d 回", n)
	}

	// 2 本伸びただけ: 解析し直さず、待たせない
	add(35)
	add(36)
	if got := l.Get("k", 0, from, to); got.Pending {
		t.Fatal("少し伸びただけで解析中にしない")
	}
	time.Sleep(50 * time.Millisecond)
	if n := runs.Load(); n != 2 {
		t.Fatalf("少し伸びただけで解析し直さない: %d 回", n)
	}

	// 古いセグメントが消えて 0〜29 番のまとまりが 3 番から始まる: 前の結果を使う
	win.segs = win.segs[3:]
	if got := l.Get("k", 0, base.Add(6*time.Second), to); got.Pending {
		t.Fatal("先頭がずれても解析中にしない")
	}
	time.Sleep(50 * time.Millisecond)
	if n := runs.Load(); n != 2 {
		t.Fatalf("先頭がずれても解析し直さない: %d 回", n)
	}

	// 10 本伸びたら解析し直す（待たせはしない）
	for i := int64(37); i < 45; i++ {
		add(i)
	}
	if got := l.Get("k", 0, from, to); got.Pending {
		t.Fatal("解析し直す間も、前の結果を出して待たせない")
	}
	deadline := time.Now().Add(5 * time.Second)
	for runs.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := runs.Load(); n != 3 {
		t.Fatalf("10 本伸びたら解析し直す: %d 回", n)
	}
}

// TestAnalyzerConcatSegments は ffmpeg で 2 秒ずつに切った TS を、ライブと同じく concat: でつないで解析する。
// セグメントの切れ目（10 秒）をまたぐ 9.5〜10.5 秒の無音を、つないだ先頭からの時刻で取り出せることを確かめる
func TestAnalyzerConcatSegments(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg がありません")
	}
	dir := t.TempDir()
	out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin",
		"-f", "lavfi", "-i", "color=red:s=320x180:r=30:d=16",
		"-f", "lavfi", "-i", "sine=f=440:d=9.5",
		"-f", "lavfi", "-i", "anullsrc=r=48000:cl=mono:d=1",
		"-f", "lavfi", "-i", "sine=f=440:d=5.5",
		"-filter_complex", "[1][2][3]concat=n=3:v=0:a=1[a]",
		"-map", "0:v", "-map", "[a]", "-c:v", "mpeg2video", "-g", "60", "-c:a", "aac",
		"-f", "segment", "-segment_time", "2", "-segment_format", "mpegts", filepath.Join(dir, "%d.ts")).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var paths []string
	for i := range 8 {
		paths = append(paths, filepath.Join(dir, strconv.Itoa(i)+".ts"))
	}
	s, err := Analyzer{FFmpeg: ffmpeg}.Run(context.Background(), []string{"-i", "concat:" + strings.Join(paths, "|")}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Silences) != 1 || math.Abs(s.Silences[0][0]-9.5) > 0.2 || math.Abs(s.Silences[0][1]-10.5) > 0.2 {
		t.Fatalf("無音 %v、9.5〜10.5 秒のはず", s.Silences)
	}
}

// TestArgsThreads は、スレッドの上限を指定したときだけ ffmpeg のスレッドを絞ることを確かめる
func TestArgsThreads(t *testing.T) {
	input := []string{"-i", "in.mp4"}
	if args := strings.Join(Args(input, Options{}), " "); strings.Contains(args, "threads") {
		t.Errorf("上限なしでも絞った: %s", args)
	}
	args := strings.Join(Args(input, Options{Threads: 1}), " ")
	if !strings.Contains(args, "-filter_threads 1 -threads 1 -i in.mp4") {
		t.Errorf("上限 1: %s", args)
	}
}

// TestRecordedCache は、解析した手がかりをディスクに残し、作り直した Recorded（再起動）でも解析し直さないことを確かめる。
// 残した形が古ければ解析し直す
func TestRecordedCache(t *testing.T) {
	var runs atomic.Int32
	run := func(context.Context, []string, Options) (Signals, error) {
		runs.Add(1)
		return Signals{Silences: [][2]float64{{1, 2}}, Cuts: []float64{3}, Logo: []float32{0.5}}, nil
	}
	logger := slog.New(slog.DiscardHandler)
	dir := t.TempDir()
	open := func() *Recorded {
		r := NewRecorded(fakeRecordedSource{finished: true}, run, nil, NewGate(1), logger)
		if err := r.UseCache(dir); err != nil {
			t.Fatal(err)
		}
		return r
	}
	wait := func(r *Recorded) Signals {
		t.Helper()
		s, err := r.Wait(context.Background(), 1, 0, "", 0)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	first := wait(open())
	second := open()
	if state, s, _ := second.Get(context.Background(), 1, 0, ""); state != Ready || !reflect.DeepEqual(s, first) {
		t.Fatalf("残した手がかりを使う: %s %+v", state, s)
	}
	if runs.Load() != 1 {
		t.Fatalf("解析し直した: %d 回", runs.Load())
	}
	// 前の形で残したものは使わない
	if err := os.WriteFile(filepath.Join(dir, "1.json"), []byte(`{"version":0,"signals":{"silences":[],"cuts":[]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	wait(open())
	if runs.Load() != 2 {
		t.Fatalf("前の形なら解析し直す: %d 回", runs.Load())
	}
}

// TestRecordedPeek は、Peek が解析を始めず、解析して残したものだけを（チャンネルを知らなくても）返すことを確かめる
func TestRecordedPeek(t *testing.T) {
	var runs atomic.Int32
	run := func(context.Context, []string, Options) (Signals, error) {
		runs.Add(1)
		return Signals{Silences: [][2]float64{{1, 2}}, Cuts: []float64{}}, nil
	}
	logger := slog.New(slog.DiscardHandler)
	dir := t.TempDir()
	r := NewRecorded(fakeRecordedSource{finished: true}, run, nil, NewGate(1), logger)
	if err := r.UseCache(dir); err != nil {
		t.Fatal(err)
	}
	if state, _, _ := r.Peek(1, 3269404144); state != Pending || runs.Load() != 0 {
		t.Fatalf("Peek で解析を始めた: %s %d", state, runs.Load())
	}
	if _, err := r.Wait(context.Background(), 1, 3269404144, "", 1); err != nil {
		t.Fatal(err)
	}
	restarted := NewRecorded(fakeRecordedSource{finished: true}, run, nil, NewGate(1), logger)
	if err := restarted.UseCache(dir); err != nil {
		t.Fatal(err)
	}
	if state, s, _ := restarted.Peek(1, 0); state != Ready || len(s.Silences) != 1 {
		t.Fatalf("残した手がかり: %s %+v", state, s)
	}
	if runs.Load() != 1 {
		t.Fatalf("解析した回数: %d", runs.Load())
	}
}
