package media

import (
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/mpegts"
)

// pcrPacket は PCR を持つ TS パケットを作る
func pcrPacket(pid int, pcr int64) []byte {
	p := make([]byte, mpegts.PacketSize)
	p[0] = 0x47
	p[1] = byte(pid >> 8 & 0x1f)
	p[2] = byte(pid)
	p[3] = 0x20 // adaptation field だけ
	p[4] = 183
	p[5] = 0x10 // PCR あり
	p[6] = byte(pcr >> 25)
	p[7] = byte(pcr >> 17)
	p[8] = byte(pcr >> 9)
	p[9] = byte(pcr >> 1)
	p[10] = byte(pcr<<7) | 0x7e
	return p
}

func nullPacket() []byte {
	p := make([]byte, mpegts.PacketSize)
	p[0], p[1], p[2], p[3] = 0x47, 0x1f, 0xff, 0x10
	return p
}

func TestFirstPCR(t *testing.T) {
	var b []byte
	b = append(b, 1, 2, 3) // Range の途中から読んだ端数
	b = append(b, nullPacket()...)
	b = append(b, pcrPacket(0x100, 12345)...)
	b = append(b, pcrPacket(0x1ff, 99999)...)
	b = append(b, nullPacket()...)

	pid, pcr, ok := firstPCR(b, -1)
	if !ok || pid != 0x100 || pcr != 12345 {
		t.Fatalf("最初の PCR: pid=%#x pcr=%d ok=%v", pid, pcr, ok)
	}
	if _, pcr, ok := firstPCR(b, 0x1ff); !ok || pcr != 99999 {
		t.Fatalf("PID を指定した PCR: pcr=%d ok=%v", pcr, ok)
	}
	if _, _, ok := firstPCR(b[:100], -1); ok {
		t.Fatal("短すぎるデータでは見つからない")
	}
}

func TestClampOffset(t *testing.T) {
	size := int64(100 * 1024 * 1024)
	if got := clampOffset(1000, size); got != 940 {
		t.Errorf("パケット境界にそろえる: %d", got)
	}
	if got := clampOffset(-5, size); got != 0 {
		t.Errorf("負は 0: %d", got)
	}
	if got := clampOffset(size, size); got > size-probeBytes {
		t.Errorf("末尾は PCR を読める分だけ手前: %d", got)
	}
}

func TestTotalSize(t *testing.T) {
	if n, err := totalSize("bytes 0-187/5789396080"); err != nil || n != 5789396080 {
		t.Fatalf("%d %v", n, err)
	}
	if _, err := totalSize(""); err == nil {
		t.Fatal("ヘッダーがなければエラー")
	}
}

func TestFeedPosition(t *testing.T) {
	start := time.Date(2026, 12, 5, 21, 0, 0, 0, time.UTC)
	// 録画を始めたばかりなら先頭から
	if got := feedPosition(start, time.Time{}, 20); got != 0 {
		t.Errorf("始めたばかり: %v", got)
	}
	// 巻き戻し用のセグメントがあるところは飛ばす
	if got := feedPosition(start, start.Add(100*time.Second), 130); got != 100 {
		t.Errorf("続きから: %v", got)
	}
	// 遅れすぎていたら最新の少し前から（再起動したときなど）
	if got := feedPosition(start, time.Time{}, 3600); got != 3597 {
		t.Errorf("最新から: %v", got)
	}
	// タイムシフトの方が先まであっても、ファイルの終わりより先からは読まない
	if got := feedPosition(start, start.Add(200*time.Second), 100); got != 97 {
		t.Errorf("ファイルの終わりまで: %v", got)
	}
}
