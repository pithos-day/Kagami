package cmsignal

import (
	"context"
	"io"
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

func name(seq int64) string { return strconv.FormatInt(seq, 10) + ".ts" }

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

// makeSegments は ffmpeg で、9.5〜10.5 秒が無音の 16 秒の映像を、ライブと同じく 2 秒ずつの TS（キーフレームはセグメントの先頭だけ）に切る
func makeSegments(t *testing.T, ffmpeg string) []string {
	t.Helper()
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
	return paths
}

// TestAnalyzerStreamSegments は、2 秒ずつの TS をつなげて標準入力に流し込み、キーフレームだけで解析する（巻き戻し用のセグメントから CM を集めるとき）。
// セグメントの切れ目（10 秒）をまたぐ無音を、つないだ先頭からの時刻で取り出し、局ロゴを見るコマがほぼ 1 秒ごとにあることを確かめる
func TestAnalyzerStreamSegments(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg がありません")
	}
	var readers []io.Reader
	for _, p := range makeSegments(t, ffmpeg) {
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		readers = append(readers, f)
	}
	s, err := Analyzer{FFmpeg: ffmpeg}.Run(context.Background(), []string{"-f", "mpegts", "-i", "pipe:0"},
		Options{KeyframesOnly: true, Logo: true, Stdin: io.MultiReader(readers...)})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Silences) != 1 || math.Abs(s.Silences[0][0]-9.5) > 0.2 || math.Abs(s.Silences[0][1]-10.5) > 0.2 {
		t.Errorf("無音 %v、9.5〜10.5 秒のはず", s.Silences)
	}
	// キーフレームはセグメントの先頭（2 秒おき）だけなので、最後のキーフレーム（14 秒）より後のコマはない。
	// i 番目のコマが i 秒なのは変わらない（局ロゴの度合いの時刻がずれない）
	if s.Frames < 14 || s.Frames > 16 {
		t.Errorf("局ロゴを見たコマ %d、14〜16 のはず", s.Frames)
	}
}
