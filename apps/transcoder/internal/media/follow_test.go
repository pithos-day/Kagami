package media

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// growingFile は読むたびに伸びていくファイルのまね。grow を呼ぶと伸びる
type growingFile struct {
	mu   sync.Mutex
	data []byte
}

func (g *growingFile) grow(b []byte) { g.mu.Lock(); g.data = append(g.data, b...); g.mu.Unlock() }

func (g *growingFile) open(_ context.Context, offset int64) (io.ReadCloser, int64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	size := int64(len(g.data))
	if offset >= size {
		return nil, 0, errors.New("416")
	}
	return io.NopCloser(bytes.NewReader(bytes.Clone(g.data[offset:]))), size, nil
}

func TestFollowReaderReadsGrowth(t *testing.T) {
	g := &growingFile{data: []byte("0123456789")}
	body, _, _ := g.open(context.Background(), 4)
	f := newFollow(context.Background(), g.open, nil, body, 4, time.Millisecond, 50*time.Millisecond)
	go func() {
		time.Sleep(5 * time.Millisecond)
		g.grow([]byte("abc"))
		time.Sleep(5 * time.Millisecond)
		g.grow([]byte("def"))
	}()
	got, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "456789abcdef" {
		t.Fatalf("伸びた分も続けて読む: %q", got)
	}
}

func TestFollowReaderCloseStopsWaiting(t *testing.T) {
	g := &growingFile{data: []byte("01")}
	body, _, _ := g.open(context.Background(), 0)
	f := newFollow(context.Background(), g.open, nil, body, 0, time.Millisecond, time.Hour)
	done := make(chan error)
	go func() {
		_, err := io.ReadAll(f)
		done <- err
	}()
	time.Sleep(10 * time.Millisecond)
	f.Close()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("止めたらエラーで終わる")
		}
	case <-time.After(time.Second):
		t.Fatal("Close で待つのをやめない")
	}
}

func TestFollowReaderEndsWhenRecordingFinished(t *testing.T) {
	g := &growingFile{data: []byte("01")}
	body, _, _ := g.open(context.Background(), 0)
	var finished atomic.Bool
	f := newFollow(context.Background(), g.open, func(context.Context) bool { return finished.Load() }, body, 0, time.Millisecond, time.Hour)
	go func() {
		time.Sleep(10 * time.Millisecond)
		// 録画の最後の書き込みと、終わったという知らせが同時に来る
		g.grow([]byte("23"))
		finished.Store(true)
	}()
	done := make(chan []byte)
	go func() {
		b, _ := io.ReadAll(f)
		done <- b
	}()
	select {
	case got := <-done:
		if string(got) != "0123" {
			t.Fatalf("最後に書かれた分まで読む: %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("録画が終わったら、伸びなくなるのを待たずに終える")
	}
}
