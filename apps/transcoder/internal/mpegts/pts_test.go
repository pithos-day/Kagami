package mpegts

import (
	"bytes"
	"testing"
)

func pesPacket(pid int, streamID byte, pts int64, adaptation int) []byte {
	p := make([]byte, PacketSize)
	p[0], p[1], p[2] = SyncByte, 0x40|byte(pid>>8), byte(pid)
	off := 4
	if adaptation > 0 {
		p[3] = 0x30
		p[4] = byte(adaptation)
		off += 1 + adaptation
	} else {
		p[3] = 0x10
	}
	h := []byte{0, 0, 1, streamID, 0, 0, 0x80, 0x80, 5,
		byte(0x21 | (pts>>29)&0x0e), byte(pts >> 22), byte(0x01 | (pts>>14)&0xfe), byte(pts >> 7), byte(0x01 | (pts<<1)&0xfe)}
	copy(p[off:], h)
	return p
}

func TestFirstVideoPTS(t *testing.T) {
	var buf bytes.Buffer
	// 音声（0xC0）の PES は飛ばし、適応フィールドのある映像の PES を読む
	buf.Write(pesPacket(0x101, 0xc0, 1000, 0))
	pts := int64(84480)*PTSHz + 15678
	buf.Write(pesPacket(0x100, 0xe0, pts, 7))
	buf.Write(pesPacket(0x100, 0xe0, pts+3003, 0))
	got, ok := FirstVideoPTS(&buf)
	if !ok || got != float64(pts)/PTSHz {
		t.Fatalf("got %v %v, want %v", got, ok, float64(pts)/PTSHz)
	}
	if _, ok := FirstVideoPTS(bytes.NewReader(pesPacket(0x101, 0xc0, 1000, 0))); ok {
		t.Error("映像がないのに見つかった")
	}
}
