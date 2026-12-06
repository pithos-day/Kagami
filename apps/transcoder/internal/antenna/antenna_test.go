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

func TestTEIFromSamples(t *testing.T) {
	start := time.Unix(100, 0)
	at := func(sec int) time.Time { return start.Add(time.Duration(sec) * time.Second) }
	if _, _, ok := teiFromSamples(nil, at(0)); ok {
		t.Fatal("記録がなければ false")
	}
	// 受信を始めて 3 秒: 窓の長さに足りないので全部
	samples := []dropSample{{at(1), 2}, {at(2), 5}, {at(3), 5}}
	if w, total, _ := teiFromSamples(samples, at(3)); w != 5 || total != 5 {
		t.Fatalf("始めてからの全部: %d %d", w, total)
	}
	// 15 秒: 5 秒の時点（窓の始まりより前の最後）からの増え方
	samples = []dropSample{{at(4), 5}, {at(5), 6}, {at(14), 9}, {at(15), 10}}
	if w, total, _ := teiFromSamples(samples, at(15)); w != 4 || total != 10 {
		t.Fatalf("直近 10 秒は 4、合計 10: %d %d", w, total)
	}
}
