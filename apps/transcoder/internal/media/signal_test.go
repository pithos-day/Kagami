package media

import (
	"bytes"
	"io"
	"testing"
	"time"
)

func tsPacket(pid int, cc byte) []byte {
	p := make([]byte, packetSize)
	p[0] = syncByte
	p[1] = byte(pid >> 8 & 0x1f)
	p[2] = byte(pid)
	p[3] = 0x10 | cc&0x0f // ペイロードだけ
	return p
}

func TestSignalMeterCountsContinuityErrors(t *testing.T) {
	m := NewSignalMeter()
	now := time.Unix(1000, 0)
	m.now = func() time.Time { return now }

	var stream []byte
	for _, cc := range []byte{0, 1, 2, 2, 3, 5, 6} { // 2 の重複は正常、3→5 が欠け
		stream = append(stream, tsPacket(0x100, cc)...)
	}
	stream = append(stream, tsPacket(nullPID, 9)...)
	bad := tsPacket(0x101, 0)
	bad[1] |= 0x80 // transport_error_indicator
	stream = append(stream, bad...)

	// パケットの途中で区切って読んでも数えられる
	r := m.Reader(&chunkReader{data: stream, size: 100})
	if _, err := io.Copy(io.Discard, r); err != nil {
		t.Fatal(err)
	}
	s := m.Signal()
	if s.Packets != 9 || s.Errors != 2 {
		t.Fatalf("パケット 9・エラー 2 のはず: %+v", s)
	}

	// 窓より古いぶんは数えない
	now = now.Add(signalWindow * time.Second)
	if s := m.Signal(); s.Packets != 0 || s.IdleSeconds != signalWindow {
		t.Fatalf("古いぶんは消える: %+v", s)
	}
}

func TestSignalMeterResync(t *testing.T) {
	m := NewSignalMeter()
	stream := append([]byte{0x00, 0x01}, tsPacket(0x100, 0)...)
	stream = append(stream, tsPacket(0x100, 1)...)
	if _, err := io.Copy(io.Discard, m.Reader(bytes.NewReader(stream))); err != nil {
		t.Fatal(err)
	}
	if s := m.Signal(); s.Packets != 2 || s.Errors != 1 {
		t.Fatalf("同期のずれを 1 回数えて立て直す: %+v", s)
	}
}

type chunkReader struct {
	data []byte
	size int
}

func (c *chunkReader) Read(p []byte) (int, error) {
	if len(c.data) == 0 {
		return 0, io.EOF
	}
	n := min(len(p), c.size, len(c.data))
	copy(p, c.data[:n])
	c.data = c.data[n:]
	return n, nil
}
