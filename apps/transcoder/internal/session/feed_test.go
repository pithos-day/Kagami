package session

import (
	"errors"
	"testing"

	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
)

// withFeed は録画中のチャンネルで、録画からの変換（feed）を作るようにする
func (h *harness) withFeed() *[]*fakePipeline {
	feeds := &[]*fakePipeline{}
	h.m.SetFeed(func(_ media.Recording, _ string, _ media.Quality, dir string) Pipeline {
		p := newFake(dir)
		*feeds = append(*feeds, p)
		return p
	}, q720)
	return feeds
}

var recording1 = []media.Recording{{ChannelID: 1, VideoFileID: 10}}

func TestFeedIsSharedWithLiveViewers(t *testing.T) {
	h := newHarness()
	feeds := h.withFeed()
	h.m.Reconcile(recording1)
	h.m.Reconcile(recording1)
	if len(*feeds) != 1 {
		t.Fatalf("録画中のチャンネルには feed を 1 本だけ作る: %d 本", len(*feeds))
	}
	id := h.m.Create(liveHBC, q720, "viewer")
	if len(h.started) != 0 {
		t.Fatal("同じ画質のライブは feed に相乗りし、チューナーから変換しない")
	}
	if key, live, _ := h.m.LiveKey(id); !live || key != "live:1:720p:main" {
		t.Fatalf("ライブのタイムシフトを見る: %s %v", key, live)
	}
	_ = h.m.Delete(id)
	if (*feeds)[0].isStopped() {
		t.Fatal("見ている人がいなくなっても、録画中は止めない")
	}

	// 録画が終わって一覧から消えたら止める
	h.m.Reconcile(nil)
	eventually(t, (*feeds)[0].isStopped)
}

func TestFeedHandsOverToLiveWhenRecordingEnds(t *testing.T) {
	h := newHarness()
	feeds := h.withFeed()
	h.m.Reconcile(recording1)
	id := h.m.Create(liveHBC, q720, "viewer")

	// 録画が終わって feed が止まったら、見ている人がいるのでライブの変換に切り替える
	(*feeds)[0].Stop()
	if s, err := h.m.Heartbeat(id); err != nil || s.Status == Failed {
		t.Fatalf("切り替えても見ている人はそのまま: %+v %v", s, err)
	}
	if len(h.started) != 1 {
		t.Fatalf("ライブの変換を始める: %d 本", len(h.started))
	}
	if d, _ := h.m.Dir(id); d != h.started[0].Dir() {
		t.Fatal("セッションは新しい変換を指す")
	}
	h.m.Reconcile(nil)
	if h.started[0].isStopped() {
		t.Fatal("録画が終わっても、見ている人がいればライブは止めない")
	}
	_ = h.m.Delete(id)
	eventually(t, h.started[0].isStopped)
}

func TestRecordingKeepsExistingLiveAndRetriesFailedFeed(t *testing.T) {
	h := newHarness()
	feeds := h.withFeed()
	id := h.m.Create(liveHBC, q720, "viewer")
	h.m.Reconcile(recording1)
	if len(*feeds) != 0 {
		t.Fatal("ライブの変換があれば、それで巻き戻し用のセグメントを作り続ける")
	}
	_ = h.m.Delete(id)
	if h.started[0].isStopped() {
		t.Fatal("録画中は、見ている人がいなくなってもライブの変換を続ける")
	}

	// ライブが止まったら feed で続ける。feed が失敗したら、しばらく待ってから作り直す
	h.started[0].fail(errors.New("受信が止まりました"))
	h.m.Reconcile(recording1)
	if len(*feeds) != 1 {
		t.Fatalf("止まったら録画から続ける: %d 本", len(*feeds))
	}
	(*feeds)[0].fail(errors.New("録画を読めません"))
	h.m.Reconcile(recording1)
	if len(*feeds) != 1 {
		t.Fatal("失敗した直後は作り直さない")
	}
	h.now = h.now.Add(feedRetry)
	h.m.Reconcile(recording1)
	if len(*feeds) != 2 {
		t.Fatalf("しばらくしたら作り直す: %d 本", len(*feeds))
	}
}
