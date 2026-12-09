package datacast

import (
	"testing"
	"time"
)

func TestHubDeliversToSubscribers(t *testing.T) {
	h := NewHub()
	a, cancelA := h.Subscribe()
	b, _ := h.Subscribe()
	h.publish([]byte{1, 2}, nil)
	if got := <-a; len(got) != 2 {
		t.Fatalf("a: %v", got)
	}
	if got := <-b; len(got) != 2 {
		t.Fatalf("b: %v", got)
	}
	cancelA()
	if _, ok := <-a; ok {
		t.Fatal("cancel したのに閉じていない")
	}
	cancelA() // 何度呼んでもよい
	h.Close()
	if _, ok := <-b; ok {
		t.Fatal("Close したのに閉じていない")
	}
	c, _ := h.Subscribe()
	if _, ok := <-c; ok {
		t.Fatal("閉じた Hub の受け手が閉じていない")
	}
}

func TestHubDropsSlowSubscriber(t *testing.T) {
	h := NewHub()
	slow, cancel := h.Subscribe()
	fast, _ := h.Subscribe()
	for range subscriberBuffer + 1 {
		h.publish([]byte{1}, nil)
		<-fast
	}
	n := 0
	for range slow {
		n++
	}
	if n != subscriberBuffer {
		t.Fatalf("溢れた受け手が %d 個受け取って閉じた", n)
	}
	cancel() // 切られたあとに呼んでもよい
	h.publish([]byte{1}, nil)
	if got := <-fast; len(got) != 1 {
		t.Fatal("ほかの受け手に届かない")
	}
}

func TestHubCopiesChunk(t *testing.T) {
	h := NewHub()
	ch, _ := h.Subscribe()
	b := []byte{1}
	h.publish(b, nil)
	b[0] = 9 // Filter は渡したスライスを使い回す
	if got := <-ch; got[0] != 1 {
		t.Fatal("渡したスライスをそのまま配っている")
	}
}

func TestHubReplaysRecentDataToNewSubscriber(t *testing.T) {
	h := NewHub()
	now := time.Unix(0, 0)
	h.now = func() time.Time { return now }
	h.publish([]byte{1, 2}, []byte{1})
	now = now.Add(replayWindow / 2)
	h.publish([]byte{3, 4}, []byte{3})
	h.publish([]byte{5}, nil) // TOT など渡し直さないものだけ

	ch, _ := h.Subscribe()
	if got := <-ch; string(got) != string([]byte{1, 3}) {
		t.Fatalf("最初に直近の分をまとめて渡す: %v", got)
	}
	h.publish([]byte{6, 7}, []byte{6})
	if got := <-ch; string(got) != string([]byte{6, 7}) {
		t.Fatalf("そのあとは届いたものすべてを渡す: %v", got)
	}

	// 古くなった分は捨てる
	now = now.Add(replayWindow/2 + time.Second)
	h.publish(nil, nil)
	late, _ := h.Subscribe()
	if got := <-late; string(got) != string([]byte{3, 6}) {
		t.Fatalf("replayWindow より古いものは渡さない: %v", got)
	}

	h.Close()
	none, _ := h.Subscribe()
	if _, ok := <-none; ok {
		t.Fatal("閉じた Hub は渡し直さない")
	}
}
