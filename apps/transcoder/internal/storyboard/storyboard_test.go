package storyboard

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// frames は n マス分の RGBA を作る。i マス目は灰色の明るさ i*2 で塗る（JPEG でも見分けられるように）
func frames(n int) []byte {
	var b []byte
	for i := range n {
		v := byte(i * 2)
		for range CellWidth * CellHeight {
			b = append(b, v, v, v, 255)
		}
	}
	return b
}

func TestStepFor(t *testing.T) {
	for _, c := range []struct {
		duration float64
		want     int
	}{{60, 2}, {900, 3}, {3600, 12}, {0, 2}} {
		if got := StepFor(c.duration); got != c.want {
			t.Errorf("StepFor(%v) = %d, want %d", c.duration, got, c.want)
		}
	}
}

func TestWriteSheets(t *testing.T) {
	dir := t.TempDir()
	m, err := writeSheets(bytes.NewReader(frames(115)), dir, 3)
	if err != nil {
		t.Fatal(err)
	}
	want := Manifest{Step: 3, Count: 115, Sheets: 2, Columns: Columns, Rows: Rows, Width: CellWidth, Height: CellHeight}
	if *m != want {
		t.Fatalf("manifest: %+v", *m)
	}
	first := decode(t, filepath.Join(dir, "0.jpg"))
	if b := first.Bounds(); b.Dx() != Columns*CellWidth || b.Dy() != Rows*CellHeight {
		t.Fatalf("1 枚目の大きさ: %v", b)
	}
	// 2 枚目は 15 マスなので 2 行だけ
	second := decode(t, filepath.Join(dir, "1.jpg"))
	if b := second.Bounds(); b.Dx() != Columns*CellWidth || b.Dy() != 2*CellHeight {
		t.Fatalf("2 枚目の大きさ: %v", b)
	}
	// 1 枚目の 23 マス目（3 行目の 4 列目）と、2 枚目の 12 マス目（=112 マス目）の色
	for _, c := range []struct {
		sheet       int
		cell, index int
	}{{0, 23, 23}, {1, 12, 112}} {
		img := first
		if c.sheet == 1 {
			img = second
		}
		x := c.cell%Columns*CellWidth + CellWidth/2
		y := c.cell/Columns*CellHeight + CellHeight/2
		r, _, _, _ := img.At(x, y).RGBA()
		if got, want := int(r>>8), c.index*2; got < want-4 || got > want+4 {
			t.Errorf("%d 枚目の %d マス目の明るさ %d, want %d", c.sheet, c.cell, got, want)
		}
	}
}

func TestWriteSheetsStopsAtMax(t *testing.T) {
	m, err := writeSheets(bytes.NewReader(frames(maxCells+5)), t.TempDir(), 2)
	if err != nil {
		t.Fatal(err)
	}
	if m.Count != maxCells {
		t.Fatalf("上限で止める: %d", m.Count)
	}
}

func decode(t *testing.T, path string) image.Image {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := jpeg.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// fakeSource は長さ 30 秒の録画。Frames は step 秒おきのマスを返す（short なら半分で終わる）
type fakeSource struct {
	recording bool
	fail      bool
	short     bool
	builds    chan int64
}

func (f *fakeSource) Duration(context.Context, int64) (float64, error) { return 30, nil }
func (f *fakeSource) Finished(context.Context, int64) bool             { return !f.recording }
func (f *fakeSource) Frames(_ context.Context, id int64, step int) (io.ReadCloser, error) {
	f.builds <- id
	if f.fail {
		return nil, errors.New("読めません")
	}
	n := 30 / step
	if f.short {
		n /= 2
	}
	return io.NopCloser(bytes.NewReader(frames(n))), nil
}

func newStore(t *testing.T, src *fakeSource) (*Store, string) {
	dir := t.TempDir()
	s, err := New(dir, 2, src, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go s.Run(ctx)
	return s, dir
}

// waitState は Get が want になるまで待つ
func waitState(t *testing.T, s *Store, id int64, want State) *Manifest {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		state, m := s.Get(context.Background(), id)
		if state == want {
			return m
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d: %s のまま（want %s）", id, state, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestStoreBuildsOnce(t *testing.T) {
	src := &fakeSource{builds: make(chan int64, 10)}
	s, dir := newStore(t, src)

	if state, _ := s.Get(context.Background(), 7); state != Pending {
		t.Fatalf("初めは作り始める: %s", state)
	}
	m := waitState(t, s, 7, Ready)
	if m.Step != 2 || m.Count != 15 || m.Sheets != 1 {
		t.Fatalf("manifest: %+v", *m)
	}
	if path, ok := s.Sheet(7, 0); !ok || path != filepath.Join(dir, "7", "0.jpg") {
		t.Fatalf("1 枚目: %q %v", path, ok)
	}
	if _, ok := s.Sheet(7, 1); ok {
		t.Fatal("ない画像は返さない")
	}
	s.Get(context.Background(), 7)
	if n := len(src.builds); n != 1 {
		t.Fatalf("作るのは 1 回: %d", n)
	}
}

func TestStoreSkipsRecordingAndFailed(t *testing.T) {
	src := &fakeSource{recording: true, builds: make(chan int64, 10)}
	s, _ := newStore(t, src)
	if state, _ := s.Get(context.Background(), 1); state != Unavailable {
		t.Fatalf("録画中は作らない: %s", state)
	}

	src.recording, src.fail = false, true
	s.Get(context.Background(), 2)
	waitState(t, s, 2, Unavailable)
	// しばらくはやり直さない
	s.Get(context.Background(), 2)
	if n := len(src.builds); n != 1 {
		t.Fatalf("失敗したらしばらく作らない: %d", n)
	}
	// 時間がたてばやり直す
	s.mu.Lock()
	s.failed[2] = time.Now().Add(-retryAfter - time.Second)
	s.mu.Unlock()
	src.fail = false
	s.Get(context.Background(), 2)
	waitState(t, s, 2, Ready)
}

func TestStoreRejectsShort(t *testing.T) {
	src := &fakeSource{short: true, builds: make(chan int64, 10)}
	s, dir := newStore(t, src)
	s.Get(context.Background(), 3)
	waitState(t, s, 3, Unavailable)
	if _, err := os.Stat(filepath.Join(dir, "3")); !os.IsNotExist(err) {
		t.Fatal("途中までのスプライト画像は残さない")
	}
}

func TestCheckCount(t *testing.T) {
	for _, c := range []struct {
		count int
		ok    bool
	}{{0, false}, {280, true}, {301, true}, {200, false}, {maxCells, false}} {
		if err := checkCount(c.count, 3600, 12); (err == nil) != c.ok {
			t.Errorf("%d 枚: %v", c.count, err)
		}
	}
}

func TestStorePrunesOldest(t *testing.T) {
	src := &fakeSource{builds: make(chan int64, 10)}
	s, dir := newStore(t, src)
	for i, id := range []int64{1, 2, 3} {
		s.Get(context.Background(), id)
		waitState(t, s, id, Ready)
		// 作った日時の順をはっきりさせる
		at := time.Now().Add(time.Duration(i-10) * time.Minute)
		_ = os.Chtimes(filepath.Join(dir, strconv.FormatInt(id, 10)), at, at)
	}
	// 3 本目を作ったあとに消すので、もう 1 本作って確かめる
	s.Get(context.Background(), 4)
	waitState(t, s, 4, Ready)
	for id, want := range map[int64]bool{1: false, 2: false, 3: true, 4: true} {
		_, err := os.Stat(filepath.Join(dir, strconv.FormatInt(id, 10)))
		if (err == nil) != want {
			t.Errorf("%d が残っているか: %v, want %v", id, err == nil, want)
		}
	}
}

func TestNewRemovesTemporary(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "5.tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := New(dir, 2, &fakeSource{}, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "5.tmp")); !os.IsNotExist(err) {
		t.Fatal("作りかけは消す")
	}
}
