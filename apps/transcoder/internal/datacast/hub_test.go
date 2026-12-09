package datacast

import (
	"testing"
)

func TestHubDeliversToSubscribers(t *testing.T) {
	h := NewHub()
	a, cancelA := h.Subscribe()
	b, _ := h.Subscribe()
	h.publish([]byte{1, 2})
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
		h.publish([]byte{1})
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
	h.publish([]byte{1})
	if got := <-fast; len(got) != 1 {
		t.Fatal("ほかの受け手に届かない")
	}
}

func TestHubCopiesChunk(t *testing.T) {
	h := NewHub()
	ch, _ := h.Subscribe()
	b := []byte{1}
	h.publish(b)
	b[0] = 9 // Filter は渡したスライスを使い回す
	if got := <-ch; got[0] != 1 {
		t.Fatal("渡したスライスをそのまま配っている")
	}
}
