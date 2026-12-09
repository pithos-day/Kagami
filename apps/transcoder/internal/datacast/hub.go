package datacast

import (
	"io"
	"sync"
	"time"
)

// subscriberBuffer は 1 人の受け手に溜めておける塊の数。溢れたら（読むのが遅すぎたら）その受け手を切る
const subscriberBuffer = 256

// replayWindow は、つないだ人に最初に渡す直近の長さ。カルーセルは長くても 10 秒ほどで一周するので、
// これだけあれば文書と絵がそろい、受信を始めてから一周を待たずに表示できる（テレビが裏で受け続けているのと同じ）
const replayWindow = 20 * time.Second

// replayMaxBytes は渡し直す分の上限（地上波で 2 Mbps × 20 秒 ≒ 5 MB）
const replayMaxBytes = 12 << 20

type replayChunk struct {
	at   time.Time
	data []byte
}

// Hub は 1 本のライブの変換から抜き出したパケットを、見ている人それぞれに配る。
// 変換は複数のセッションで共有し、入力を開き直しても（やり直し）同じ Hub に流す。
// 見ている人がいなくても直近 replayWindow 分を持ち、つないだ人にまず渡す
type Hub struct {
	now func() time.Time

	mu          sync.Mutex
	subs        map[chan []byte]struct{}
	closed      bool
	replay      []replayChunk
	replayBytes int
}

func NewHub() *Hub { return &Hub{now: time.Now, subs: map[chan []byte]struct{}{}} }

// Writer は入力を 1 本開くたびに作る書き込み先。抜き出したパケットを受け手に配る。
// 変換への入力の途中に挟むので、受け手が遅くても待たない
func (h *Hub) Writer() io.Writer {
	return NewFilter(h.publish)
}

func (h *Hub) publish(out, keep []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.remember(keep)
	if len(h.subs) == 0 {
		return
	}
	chunk := append([]byte(nil), out...)
	for ch := range h.subs {
		select {
		case ch <- chunk:
		default:
			delete(h.subs, ch)
			close(ch)
		}
	}
}

// remember は渡し直す分に足し、古いものと上限を超えた分を捨てる
func (h *Hub) remember(keep []byte) {
	now := h.now()
	if len(keep) > 0 {
		h.replay = append(h.replay, replayChunk{at: now, data: append([]byte(nil), keep...)})
		h.replayBytes += len(keep)
	}
	drop := 0
	for drop < len(h.replay) && (now.Sub(h.replay[drop].at) > replayWindow || h.replayBytes > replayMaxBytes) {
		h.replayBytes -= len(h.replay[drop].data)
		drop++
	}
	if drop > 0 {
		h.replay = append(h.replay[:0], h.replay[drop:]...)
	}
}

// Subscribe は受け手を加える。最初に直近 replayWindow 分をまとめて渡し、そのあとは届くたびに渡す。
// チャンネルは Hub が閉じるか、受け手が溢れるか、cancel を呼ぶと閉じる
func (h *Hub) Subscribe() (<-chan []byte, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	ch := make(chan []byte, subscriberBuffer)
	if h.closed {
		close(ch)
		return ch, func() {}
	}
	if h.replayBytes > 0 {
		first := make([]byte, 0, h.replayBytes)
		for _, c := range h.replay {
			first = append(first, c.data...)
		}
		ch <- first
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
	h.replay = nil
	h.replayBytes = 0
	for ch := range h.subs {
		delete(h.subs, ch)
		close(ch)
	}
}
