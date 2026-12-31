package session

import (
	"errors"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/datacast"
	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
)

type fakePipeline struct {
	dir   string
	ready chan struct{}
	done  chan struct{}
	hub   *datacast.Hub

	mu      sync.Mutex
	err     error
	stopped bool
}

func newFake(dir string) *fakePipeline {
	return &fakePipeline{dir: dir, ready: make(chan struct{}), done: make(chan struct{}), hub: datacast.NewHub()}
}

func (f *fakePipeline) Dir() string             { return f.dir }
func (f *fakePipeline) Ready() <-chan struct{}  { return f.ready }
func (f *fakePipeline) Done() <-chan struct{}   { return f.done }
func (f *fakePipeline) StartPosition() float64  { return 0 }
func (f *fakePipeline) Signal() *media.Signal   { return nil }
func (f *fakePipeline) Datacast() *datacast.Hub { return f.hub }
func (f *fakePipeline) Err() error              { f.mu.Lock(); defer f.mu.Unlock(); return f.err }
func (f *fakePipeline) Stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.stopped {
		f.stopped = true
		close(f.done)
	}
}
func (f *fakePipeline) isStopped() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.stopped }
func (f *fakePipeline) fail(err error) {
	f.mu.Lock()
	f.err = err
	f.mu.Unlock()
	f.Stop()
}

type harness struct {
	m       *Manager
	started []*fakePipeline
	now     time.Time
}

func newHarness() *harness {
	h := &harness{now: time.Unix(0, 0)}
	h.m = NewManager(func(_ media.Source, _ media.Quality, dir string) Pipeline {
		p := newFake(dir)
		h.started = append(h.started, p)
		return p
	}, "/work", 30*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.m.now = func() time.Time { return h.now }
	return h
}

// Stop はロックの外で非同期に呼ばれるので、少し待って確かめる
func eventually(t *testing.T, cond func() bool) {
	t.Helper()
	for range 100 {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("条件が満たされませんでした")
}

var (
	q720    = media.Quality{Name: "720p"}
	q480    = media.Quality{Name: "480p"}
	liveHBC = media.Source{Kind: media.Live, ChannelID: 1}
)

func TestLiveIsSharedAndStopsWithLastViewer(t *testing.T) {
	h := newHarness()
	a := h.m.Create(liveHBC, q720, "viewer")
	b := h.m.Create(liveHBC, q720, "viewer")
	if len(h.started) != 1 {
		t.Fatalf("同じ放送局と画質は 1 本を共有する: %d 本", len(h.started))
	}
	if da, _ := h.m.Dir(a); da != h.started[0].Dir() {
		t.Fatal("共有したパイプラインの出力先を返す")
	}

	_ = h.m.Delete(a)
	time.Sleep(5 * time.Millisecond)
	if h.started[0].isStopped() {
		t.Fatal("まだ視聴者がいるので止めない")
	}
	_ = h.m.Delete(b)
	eventually(t, h.started[0].isStopped)
}

func TestListIsInCreationOrder(t *testing.T) {
	h := newHarness()
	want := []string{"e", "b", "d", "a", "c", "f"}
	var gone string
	for i, viewer := range want {
		if i == 3 {
			gone = h.m.Create(liveHBC, q720, "gone")
		}
		h.m.Create(liveHBC, q720, viewer)
	}
	if err := h.m.Delete(gone); err != nil {
		t.Fatal(err)
	}
	// map の順は毎回変わるので、繰り返し確かめる
	for range 20 {
		var got []string
		for _, info := range h.m.List() {
			got = append(got, info.Viewer)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("見始めた順に並ぶはず: got %v, want %v", got, want)
		}
	}
}

func TestDatacastOnlyForLive(t *testing.T) {
	h := newHarness()
	live := h.m.Create(liveHBC, q720, "viewer")
	rec := h.m.Create(media.Source{Kind: media.Recorded, VideoFileID: 1}, q720, "viewer")
	if hub, err := h.m.Datacast(live); err != nil || hub != h.started[0].hub {
		t.Fatalf("ライブは共有している変換の配り先を返す: %v %v", hub, err)
	}
	if hub, err := h.m.Datacast(rec); err != nil || hub != nil {
		t.Fatalf("録画は配り先がない: %v %v", hub, err)
	}
	if _, err := h.m.Datacast("none"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ないセッション: %v", err)
	}
}

func TestDifferentQualityOrRecordedIsNotShared(t *testing.T) {
	h := newHarness()
	h.m.Create(liveHBC, q720, "viewer")
	h.m.Create(liveHBC, q480, "viewer")
	rec := media.Source{Kind: media.Recorded, VideoFileID: 1}
	h.m.Create(rec, q720, "viewer")
	h.m.Create(rec, q720, "viewer")
	if len(h.started) != 4 {
		t.Fatalf("画質違いと録画は共有しない: %d 本", len(h.started))
	}
}

func TestStateFollowsPipeline(t *testing.T) {
	h := newHarness()
	id := h.m.Create(liveHBC, q720, "viewer")
	if s, _ := h.m.Heartbeat(id); s.Status != Starting {
		t.Fatalf("最初は starting: %+v", s)
	}
	close(h.started[0].ready)
	if s, _ := h.m.Heartbeat(id); s.Status != Ready {
		t.Fatalf("準備ができたら ready: %+v", s)
	}
	h.started[0].fail(errors.New("割り込まれた"))
	if s, _ := h.m.Heartbeat(id); s.Status != Failed || s.Error != "割り込まれた" {
		t.Fatalf("失敗したら error と理由: %+v", s)
	}
}

func TestFailedPipelineIsRecreatedForNewViewer(t *testing.T) {
	h := newHarness()
	h.m.Create(liveHBC, q720, "viewer")
	h.started[0].fail(errors.New("チューナーなし"))
	h.m.Create(liveHBC, q720, "viewer")
	if len(h.started) != 2 {
		t.Fatal("失敗したパイプラインには相乗りせず作り直す")
	}
}

func TestExpireRemovesIdleSessions(t *testing.T) {
	h := newHarness()
	idle := h.m.Create(liveHBC, q720, "viewer")
	active := h.m.Create(media.Source{Kind: media.Live, ChannelID: 2}, q720, "viewer")

	h.now = h.now.Add(20 * time.Second)
	_, _ = h.m.Heartbeat(active)
	h.now = h.now.Add(20 * time.Second)
	h.m.Expire()

	if _, err := h.m.Heartbeat(idle); !errors.Is(err, ErrNotFound) {
		t.Fatal("heartbeat が途切れたセッションは消える")
	}
	if _, err := h.m.Heartbeat(active); err != nil {
		t.Fatal("heartbeat を送っているセッションは残る")
	}
	eventually(t, h.started[0].isStopped)
	if h.started[1].isStopped() {
		t.Fatal("視聴中のパイプラインは止めない")
	}
}

func TestAmbientYieldsToViewerWhenTunersAreBusy(t *testing.T) {
	h := newHarness()
	busy := false
	h.m.SetTunerBusy(func(int64) bool { return busy })
	q, _ := media.FindQuality("720p")

	ambient := h.m.Create(media.Source{Kind: media.Live, ChannelID: 1, Ambient: true}, q, "")
	sameChannel := h.m.Create(media.Source{Kind: media.Live, ChannelID: 2, Ambient: true}, q, "")
	// 空きがあれば止めない
	h.m.Create(media.Source{Kind: media.Live, ChannelID: 3}, q, "a")
	if _, err := h.m.Heartbeat(ambient); err != nil {
		t.Fatal("空きがあるうちは流し続ける")
	}

	busy = true
	h.m.Create(media.Source{Kind: media.Live, ChannelID: 2}, q, "b")
	if _, err := h.m.Heartbeat(ambient); !errors.Is(err, ErrNotFound) {
		t.Fatalf("別のチャンネルで流していた再生は止める: %v", err)
	}
	eventually(t, h.started[0].isStopped)
	if _, err := h.m.Heartbeat(sameChannel); err != nil {
		t.Fatal("同じチャンネルはチューナーを共有できるので止めない")
	}
}

func TestCloseStopsEverything(t *testing.T) {
	h := newHarness()
	h.m.Create(liveHBC, q720, "viewer")
	h.m.Create(media.Source{Kind: media.Recorded, VideoFileID: 1}, q720, "viewer")
	h.m.Close()
	for _, p := range h.started {
		if !p.isStopped() {
			t.Fatal("Close は止め終わるまで待つ")
		}
	}
}

func TestAmbientSharesPipelineWithViewer(t *testing.T) {
	h := newHarness()
	busy := true
	h.m.SetTunerBusy(func(int64) bool { return busy })
	q, _ := media.FindQuality("720p")

	// トップページで流している変換に、選んで見る人が相乗りする（準備を待たずに映る）
	ambient := h.m.Create(media.Source{Kind: media.Live, ChannelID: 1, Ambient: true}, q, "")
	viewer := h.m.Create(media.Source{Kind: media.Live, ChannelID: 1}, q, "a")
	if len(h.started) != 1 {
		t.Fatalf("同じチャンネルは 1 本の変換を共有する: %d 本", len(h.started))
	}
	if key, live, err := h.m.LiveKey(viewer); err != nil || !live || key != "live:1:720p:main" {
		t.Fatalf("タイムシフトのキー: %q %v %v", key, live, err)
	}

	// 見ている人がいる変換は、別のチャンネルの視聴が来ても止めない
	h.m.Create(media.Source{Kind: media.Live, ChannelID: 2}, q, "b")
	if _, err := h.m.Heartbeat(ambient); err != nil {
		t.Fatal("見ている人がいる変換は止めない")
	}
	if h.started[0].isStopped() {
		t.Fatal("変換は続ける")
	}
}

func TestLiveLingersAfterLastWatcherLeaves(t *testing.T) {
	h := newHarness()
	h.m.SetLinger(3 * time.Minute)
	id := h.m.Create(liveHBC, q720, "viewer")
	_ = h.m.Delete(id)

	h.now = h.now.Add(2 * time.Minute)
	h.m.Expire()
	time.Sleep(5 * time.Millisecond)
	if h.started[0].isStopped() {
		t.Fatal("期限までは受信を続ける")
	}

	// リロードして戻ってきたら、同じ変換に相乗りする
	again := h.m.Create(liveHBC, q720, "viewer")
	if len(h.started) != 1 {
		t.Fatalf("受信を続けていた変換を使う: %d 本", len(h.started))
	}
	_ = h.m.Delete(again)
	h.now = h.now.Add(2 * time.Minute)
	h.m.Expire()
	time.Sleep(5 * time.Millisecond)
	if h.started[0].isStopped() {
		t.Fatal("戻ってきたら期限を数え直す")
	}
	h.now = h.now.Add(2 * time.Minute)
	h.m.Expire()
	eventually(t, h.started[0].isStopped)
}

func TestLingeringYieldsTunerToAnotherChannel(t *testing.T) {
	h := newHarness()
	h.m.SetLinger(3 * time.Minute)
	busy := false
	h.m.SetTunerBusy(func(int64) bool { return busy })
	id := h.m.Create(liveHBC, q720, "viewer")
	_ = h.m.Delete(id)

	busy = true
	h.m.Create(media.Source{Kind: media.Live, ChannelID: 2}, q720, "viewer")
	eventually(t, h.started[0].isStopped)
}

func TestAmbientAndRecordedDoNotLinger(t *testing.T) {
	h := newHarness()
	h.m.SetLinger(3 * time.Minute)
	home := h.m.Create(media.Source{Kind: media.Live, ChannelID: 1, Ambient: true}, q720, "viewer")
	rec := h.m.Create(media.Source{Kind: media.Recorded, VideoFileID: 1}, q720, "viewer")
	_ = h.m.Delete(home)
	_ = h.m.Delete(rec)
	eventually(t, h.started[0].isStopped)
	eventually(t, h.started[1].isStopped)
}

func TestLingeringPipelineThatFailedIsRemoved(t *testing.T) {
	h := newHarness()
	h.m.SetLinger(3 * time.Minute)
	id := h.m.Create(liveHBC, q720, "viewer")
	_ = h.m.Delete(id)
	h.started[0].fail(errors.New("録画に割り込まれた"))
	h.m.Expire()
	h.m.Create(liveHBC, q720, "viewer")
	if len(h.started) != 2 {
		t.Fatalf("止まった変換には相乗りせず作り直す: %d 本", len(h.started))
	}
}

func TestNoLingerWhenAnotherChannelIsStarting(t *testing.T) {
	h := newHarness()
	h.m.SetLinger(3 * time.Minute)
	busy := false
	h.m.SetTunerBusy(func(int64) bool { return busy })
	old := h.m.Create(liveHBC, q720, "viewer")
	close(h.started[0].ready)
	// チャンネルを切り替えると、新しいチャンネルを開いてから前のチャンネルを閉じることがある
	busy = true
	h.m.Create(media.Source{Kind: media.Live, ChannelID: 2}, q720, "viewer")
	_ = h.m.Delete(old)
	eventually(t, h.started[0].isStopped)
}

func TestLingeringStopsWhenAnotherChannelStartsLater(t *testing.T) {
	h := newHarness()
	h.m.SetLinger(3 * time.Minute)
	id := h.m.Create(liveHBC, q720, "viewer")
	_ = h.m.Delete(id)
	// チューナーに空きがあると判断して開いた（Create では譲らない）が、まだ準備中
	h.m.Create(media.Source{Kind: media.Live, ChannelID: 2}, q720, "viewer")
	time.Sleep(5 * time.Millisecond)
	if h.started[0].isStopped() {
		t.Fatal("空きがあるときは Create では止めない")
	}
	h.m.Expire()
	eventually(t, h.started[0].isStopped)
}

func TestAmbientDoesNotEndLinger(t *testing.T) {
	h := newHarness()
	h.m.SetLinger(3 * time.Minute)
	id := h.m.Create(liveHBC, q720, "viewer")
	_ = h.m.Delete(id)
	// トップページで同じチャンネルを流して、ほかのページへ移った
	home := h.m.Create(media.Source{Kind: media.Live, ChannelID: 1, Ambient: true}, q720, "viewer")
	_ = h.m.Delete(home)
	h.now = h.now.Add(time.Minute)
	h.m.Expire()
	time.Sleep(5 * time.Millisecond)
	if h.started[0].isStopped() {
		t.Fatal("期限まで受信を続ける")
	}
	h.now = h.now.Add(3 * time.Minute)
	h.m.Expire()
	eventually(t, h.started[0].isStopped)
}
