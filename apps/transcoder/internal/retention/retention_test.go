package retention

import (
	"testing"
	"time"
)

type item struct {
	start, end time.Time
	size       int64
}

type bucket struct{ items []item }

func (b *bucket) DropEndedBy(cutoff time.Time) {
	for len(b.items) > 0 && !b.items[0].end.After(cutoff) {
		b.items = b.items[1:]
	}
}

func (b *bucket) Usage() (int64, time.Time, bool) {
	var size int64
	for _, it := range b.items {
		size += it.size
	}
	if len(b.items) == 0 {
		return size, time.Time{}, false
	}
	return size, b.items[0].start, true
}

func (b *bucket) DropOldest() {
	if len(b.items) > 0 {
		b.items = b.items[1:]
	}
}

var base = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func at(sec int) time.Time { return base.Add(time.Duration(sec) * time.Second) }

// items は from 秒から 10 秒ずつ、100 バイトのものを n 個作る
func items(from, n int) []item {
	var s []item
	for i := range n {
		s = append(s, item{start: at(from + i*10), end: at(from + (i+1)*10), size: 100})
	}
	return s
}

func TestPruneDropsEnded(t *testing.T) {
	a := &bucket{items: items(0, 5)} // 0〜50 秒
	Prune([]*bucket{a}, at(20), 0)
	if len(a.items) != 3 || !a.items[0].start.Equal(at(20)) {
		t.Fatalf("20 秒までに終わったものだけ消すはず: %+v", a.items)
	}
}

func TestPruneDropsOldestAcrossBuckets(t *testing.T) {
	a := &bucket{items: items(0, 3)}  // 0〜30 秒
	b := &bucket{items: items(15, 3)} // 15〜45 秒
	Prune([]*bucket{a, b}, time.Time{}, 400)
	// 合計 600 から、一番古い 0 秒と 10 秒のもの（どちらも a）を消して 400 にする
	if len(a.items) != 1 || len(b.items) != 3 {
		t.Fatalf("a %d 個、b %d 個", len(a.items), len(b.items))
	}
	Prune([]*bucket{a, b}, time.Time{}, 100)
	if len(a.items) != 0 || len(b.items) != 1 || !b.items[0].start.Equal(at(35)) {
		t.Fatalf("a %d 個、b %+v", len(a.items), b.items)
	}
}
