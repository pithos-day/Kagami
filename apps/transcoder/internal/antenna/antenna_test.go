package antenna

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"
)

// blockingStream は閉じるまで読み手を待たせるストリーム（放送の受信の代わり）
type blockingStream struct {
	once   sync.Once
	closed chan struct{}
}

func newStream() *blockingStream { return &blockingStream{closed: make(chan struct{})} }

func (b *blockingStream) Read([]byte) (int, error) {
	<-b.closed
	return 0, io.EOF
}

func (b *blockingStream) Close() error {
	b.once.Do(func() { close(b.closed) })
	return nil
}

type harness struct {
	p       *Prober
	now     time.Time
	mu      sync.Mutex
	opened  []int64
	yielded []int64
	streams []*blockingStream
	openErr error
}

func newHarness() *harness {
	h := &harness{now: time.Unix(0, 0)}
	h.p = New(func(ctx context.Context, id int64) (io.ReadCloser, error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.opened = append(h.opened, id)
		if h.openErr != nil {
			return nil, h.openErr
		}
		s := newStream()
		h.streams = append(h.streams, s)
		go func() {
			<-ctx.Done()
			s.Close()
		}()
		return s, nil
	}, func(id int64) { h.yielded = append(h.yielded, id) }, 10*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.p.now = func() time.Time { return h.now }
	return h
}

func eventually(t *testing.T, cond func() bool) {
	t.Helper()
	for range 200 {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("条件が満たされませんでした")
}

func (h *harness) closed(i int) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if i >= len(h.streams) {
		return false
	}
	select {
	case <-h.streams[i].closed:
		return true
	default:
		return false
	}
}

func TestPollStartsAndReportsReceiving(t *testing.T) {
	h := newHarness()
	if s := h.p.Poll(1); s.Status != Tuning || s.ChannelID != 1 {
		t.Fatalf("最初は選局待ち: %+v", s)
	}
	if len(h.yielded) != 1 || h.yielded[0] != 1 {
		t.Fatalf("測る前にチューナーを空けてもらう: %v", h.yielded)
	}
	eventually(t, func() bool { return h.p.Poll(1).Status == Receiving })
}

func TestSwitchingChannelStopsPrevious(t *testing.T) {
	h := newHarness()
	h.p.Poll(1)
	eventually(t, func() bool { return h.p.Poll(1).Status == Receiving })
	h.p.Poll(2)
	eventually(t, func() bool { return h.closed(0) })
}

func TestExpireStopsWhenNotPolled(t *testing.T) {
	h := newHarness()
	h.p.Poll(1)
	eventually(t, func() bool { return h.p.Poll(1).Status == Receiving })
	h.now = h.now.Add(11 * time.Second)
	h.p.Expire()
	eventually(t, func() bool { return h.closed(0) })
}

func TestFailureIsReportedThenRetried(t *testing.T) {
	h := newHarness()
	h.openErr = errors.New("チューナーを確保できませんでした")
	h.p.Poll(1)
	eventually(t, func() bool { return h.p.Poll(1).Status == Failed })
	h.mu.Lock()
	n := len(h.opened)
	h.mu.Unlock()
	h.p.Poll(1)
	eventually(t, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return len(h.opened) > n
	})
}
