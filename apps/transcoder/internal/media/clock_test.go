package media

import (
	"testing"
	"time"
)

func TestBroadcastClockAlign(t *testing.T) {
	c := NewBroadcastClock()
	base := time.Date(2026, 12, 15, 2, 0, 0, 0, time.UTC)
	// 先に始めた変換の時刻を覚える
	if got := c.Align(1, 1000, base); !got.Equal(base) {
		t.Fatalf("最初の組: %v", got)
	}
	// あとから始めた変換は 360 ms 遅い時刻を付けるが、PTS の差で決めた時刻にそろえる
	if got := c.Align(1, 1010, base.Add(10*time.Second+360*time.Millisecond)); !got.Equal(base.Add(10 * time.Second)) {
		t.Errorf("あとから始めた変換: %v", got.Sub(base))
	}
	// 別のチャンネルは別の組
	other := base.Add(time.Hour)
	if got := c.Align(2, 1010, other); !got.Equal(other) {
		t.Errorf("別のチャンネル: %v", got)
	}
	// PTS が一周しても続けて数える
	if got := c.Align(1, 1000+20-ptsWrap, base.Add(20*time.Second+100*time.Millisecond)); got.Sub(base) != 20*time.Second {
		t.Errorf("PTS が一周したあと: %v", got.Sub(base))
	}
	// PTS が飛んだら（組から離れすぎ）、ffmpeg の時刻を使って覚え直す
	jumped := base.Add(30 * time.Second)
	if got := c.Align(1, 5000, jumped); !got.Equal(jumped) {
		t.Errorf("PTS が飛んだ: %v", got.Sub(base))
	}
	if got := c.Align(1, 5002, jumped.Add(2*time.Second+300*time.Millisecond)); got.Sub(jumped) != 2*time.Second {
		t.Errorf("覚え直したあと: %v", got.Sub(jumped))
	}
}

func TestInputStart(t *testing.T) {
	var s inputStart
	if _, ok := s.Start(); ok {
		t.Fatal("書かれる前に見つかった")
	}
	// 行の途中で分かれて書かれても読む
	_, _ = s.Write([]byte("Input #0, mpegts, from 'pipe:0':\n  Duration: N/A, sta"))
	_, _ = s.Write([]byte("rt: 84478.773489, bitrate: N/A\n"))
	if v, ok := s.Start(); !ok || v != 84478.773489 {
		t.Errorf("got %v %v", v, ok)
	}
}
