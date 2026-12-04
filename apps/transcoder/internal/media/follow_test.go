package media

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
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
	f := newFollow(context.Background(), g.open, body, 4, time.Millisecond, 50*time.Millisecond)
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
	f := newFollow(context.Background(), g.open, body, 0, time.Millisecond, time.Hour)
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
