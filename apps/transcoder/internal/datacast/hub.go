package datacast

import (
	"io"
	"sync"
)

// subscriberBuffer は 1 人の受け手に溜めておける塊の数。溢れたら（読むのが遅すぎたら）その受け手を切る
const subscriberBuffer = 256

// Hub は 1 本のライブの変換から抜き出したパケットを、見ている人それぞれに配る。
// 変換は複数のセッションで共有し、入力を開き直しても（やり直し）同じ Hub に流す
type Hub struct {
	mu     sync.Mutex
	subs   map[chan []byte]struct{}
	closed bool
}

func NewHub() *Hub { return &Hub{subs: map[chan []byte]struct{}{}} }

// Writer は入力を 1 本開くたびに作る書き込み先。抜き出したパケットを受け手に配る。
// 変換への入力の途中に挟むので、受け手が遅くても待たない
func (h *Hub) Writer() io.Writer {
	return NewFilter(h.publish)
}

func (h *Hub) publish(b []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.subs) == 0 {
		return
	}
	chunk := append([]byte(nil), b...)
	for ch := range h.subs {
		select {
		case ch <- chunk:
		default:
			delete(h.subs, ch)
			close(ch)
		}
	}
}

// Subscribe は受け手を加える。チャンネルは Hub が閉じるか、受け手が溢れるか、cancel を呼ぶと閉じる
func (h *Hub) Subscribe() (<-chan []byte, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	ch := make(chan []byte, subscriberBuffer)
	if h.closed {
		close(ch)
		return ch, func() {}
	}
	h.subs[ch] = struct{}{}
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if _, ok := h.subs[ch]; ok {
			delete(h.subs, ch)
			close(ch)
		}
	}
}

// Close は変換が終わったときに呼ぶ。受け手のチャンネルをすべて閉じる
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for ch := range h.subs {
		delete(h.subs, ch)
		close(ch)
	}
}
