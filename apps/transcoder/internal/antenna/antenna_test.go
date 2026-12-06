package antenna

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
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

func TestNoSignalWhenTunerWasAssigned(t *testing.T) {
	for _, tc := range []struct {
		name     string
		assigned bool
		want     error
	}{
		{"チューナーが割り当てられていれば電波をつかめなかった", true, ErrNoSignal},
		{"割り当てられていなければチューナーが空かなかった", false, media.ErrTunerBusy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asked := make(chan struct{})
			var once sync.Once
			p := New(func(ctx context.Context, id int64) (io.ReadCloser, error) {
				// Mirakurun に聞きに行くまで選局を待たせる
				select {
				case <-asked:
				case <-time.After(time.Second):
				}
				return nil, media.ErrTunerBusy
			}, nil, 10*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
			p.SetUsage(func(context.Context, int64) (media.ServiceUsage, bool) {
				defer once.Do(func() { close(asked) })
				return media.ServiceUsage{Tuner: "GV-M2TV"}, tc.assigned
			})
			p.Poll(1)
			var s State
			eventually(t, func() bool {
				s = p.Poll(1)
				return s.Status == Failed
			})
			if s.Error != tc.want.Error() {
				t.Fatalf("理由: %q", s.Error)
			}
		})
	}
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

func TestMergeErrors(t *testing.T) {
	// TEI のパケットは Mirakurun が捨てるので、欠けとしても見える。二重に数えない
	if p, e := mergeErrors(1000, 30, 40); p != 1040 || e != 40 {
		t.Fatalf("%d %d", p, e)
	}
	// TEI 以外の欠け（USB のあふれなど）のほうが多ければ、そちら
	if p, e := mergeErrors(1000, 50, 0); p != 1000 || e != 50 {
		t.Fatalf("%d %d", p, e)
	}
}

func TestStateCN(t *testing.T) {
	h := newHarness()
	pr := &probe{channelID: 1, meter: nil}
	if s := h.p.stateOf(pr); s.CNStatus != CNOff || s.CN != nil {
		t.Fatalf("設定していなければ off: %+v", s)
	}
	h.p.SetCN(func(context.Context, string) (float64, bool) { return 0, false })
	if s := h.p.stateOf(pr); s.CNStatus != CNPending {
		t.Fatalf("まだ読みに行っていない: %+v", s)
	}
	pr.cnTried = true
	if s := h.p.stateOf(pr); s.CNStatus != CNUnavailable {
		t.Fatalf("読みに行ったが読めない: %+v", s)
	}
	pr.cn, pr.cnAt = 19.4, h.now.Add(-time.Second)
	if s := h.p.stateOf(pr); s.CNStatus != CNOK || s.CN == nil || *s.CN != 19.4 {
		t.Fatalf("読めた値: %+v", s)
	}
	pr.cnAt = h.now.Add(-cnStale)
	if s := h.p.stateOf(pr); s.CNStatus != CNUnavailable || s.CN != nil {
		t.Fatalf("古い値は出さない: %+v", s)
	}
}

func TestStateJSONHasTEI(t *testing.T) {
	// 画面は signal.tei と total.tei を読む。受信状況の項目と同じ階層に並べる
	s := State{
		Signal: Signal{Signal: media.Signal{Packets: 10, Errors: 2}, TEI: 1},
		Total:  Total{SignalTotal: media.SignalTotal{Packets: 20, Errors: 3}, TEI: 2},
	}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Signal map[string]float64 `json:"signal"`
		Total  map[string]float64 `json:"total"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.Signal["tei"] != 1 || got.Signal["packets"] != 10 || got.Total["tei"] != 2 || got.Total["errors"] != 3 {
		t.Fatalf("%s", b)
	}
}
