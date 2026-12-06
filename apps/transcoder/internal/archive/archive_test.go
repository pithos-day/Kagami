package archive

import (
	"bytes"
	"encoding/base64"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/pithos-day/kagami/apps/transcoder/internal/mpegts"
)

// tsPacket は PID とペイロードから TS パケットを作る（足りない分は 0xff で埋める）
func tsPacket(pid int, start bool, scrambled bool, data []byte) []byte {
	p := make([]byte, mpegts.PacketSize)
	p[0] = mpegts.SyncByte
	p[1] = byte(pid >> 8 & 0x1f)
	if start {
		p[1] |= 0x40
	}
	p[2] = byte(pid)
	p[3] = 0x10
	if scrambled {
		p[3] |= 0x80
	}
	copy(p[4:], data)
	for i := 4 + len(data); i < mpegts.PacketSize; i++ {
		p[i] = 0xff
	}
	return p
}

func pat(pmtPID int) []byte {
	return []byte{0x00, // pointer_field
		0x00, 0xb0, 0x11, 0, 1, 0xc1, 0, 0,
		0, 0, 0xe0, 0x10, // NIT
		0, 1, 0xe0 | byte(pmtPID>>8), byte(pmtPID),
		0, 0, 0, 0} // CRC
}

func pmt(streamTypes ...byte) []byte {
	es := []byte{}
	for i, t := range streamTypes {
		pid := 0x110 + i
		es = append(es, t, 0xe0|byte(pid>>8), byte(pid), 0xf0, 0)
	}
	length := 9 + len(es) + 4
	s := []byte{0x00, 0x02, 0xb0 | byte(length>>8), byte(length), 0, 1, 0xc1, 0, 0, 0xe1, 0x00, 0xf0, 0}
	s = append(s, es...)
	return append(s, 0, 0, 0, 0)
}

func TestTSStats(t *testing.T) {
	var ts []byte
	ts = append(ts, tsPacket(0, true, false, pat(0x1f0))...)
	ts = append(ts, tsPacket(0x1f0, true, false, pmt(0x02, 0x0f, 0x0f, 0x06))...)
	for range 98 {
		ts = append(ts, tsPacket(0x100, false, false, nil)...)
	}
	s := newTSStats()
	// 半端な長さで分けて書いても数えられる
	_, _ = s.Write(ts[:300])
	_, _ = s.Write(ts[300:])
	if s.packets != 100 || s.maxAudio != 2 || s.scrambledOverOnePercent() {
		t.Fatalf("packets=%d maxAudio=%d scrambled=%d", s.packets, s.maxAudio, s.scrambled)
	}
	_, _ = s.Write(tsPacket(0x100, false, true, nil))
	_, _ = s.Write(tsPacket(0x100, false, true, nil))
	if !s.scrambledOverOnePercent() {
		t.Fatalf("2/102 のスクランブルは 1%% を超える")
	}
}

func pes(pts int64, data []byte) []byte {
	length := 3 + 5 + len(data)
	b := []byte{0, 0, 1, 0xbd, byte(length >> 8), byte(length), 0x80, 0x80, 5,
		byte(0x21 | (pts>>30&0x07)<<1), byte(pts >> 22), byte(pts>>14 | 1), byte(pts >> 7), byte(pts<<1 | 1)}
	return append(b, data...)
}

func TestReadCaptions(t *testing.T) {
	long := bytes.Repeat([]byte{0xab}, 300) // 2 パケットに分かれる
	var ts []byte
	ts = append(ts, tsPacket(0, true, false, pat(0x1000))...)
	first := pes(90000*3/2, long)
	ts = append(ts, tsPacket(0x100, true, false, first[:184])...)
	ts = append(ts, tsPacket(0x100, false, false, first[184:])...)
	ts = append(ts, tsPacket(0x100, true, false, pes(90000*10, []byte("ID3")))...)

	got, err := readCaptions(bytes.NewReader(ts))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("len=%d", len(got))
	}
	if got[0].T != 1.5 || got[0].D != base64.StdEncoding.EncodeToString(long) {
		t.Fatalf("first=%+v", got[0].T)
	}
	if got[1].T != 10 || got[1].D != base64.StdEncoding.EncodeToString([]byte("ID3")) {
		t.Fatalf("second=%+v", got[1])
	}
}

func TestCloseDuration(t *testing.T) {
	cases := []struct {
		mp4, ts float64
		want    bool
	}{
		{3600, 3605, true},
		{3600, 3630, true},  // 1% 以内
		{3600, 3700, false}, // 1% を超える
		{50, 61, false},     // 10 秒を超える
		{50, 0, true},       // TS の長さが分からない
		{0, 0, false},
	}
	for _, c := range cases {
		if got := closeDuration(c.mp4, c.ts); got != c.want {
			t.Errorf("closeDuration(%v, %v) = %v", c.mp4, c.ts, got)
		}
	}
}

func TestParseProbe(t *testing.T) {
	r, err := parseProbe([]byte(`{"streams":[{"codec_type":"video"},{"codec_type":"audio"}],"format":{"duration":"12.5"}}`))
	if err != nil || !r.video || !r.audio || r.duration != 12.5 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestNewKeepsDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "5"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := New(dir, Tools{}, "", nil, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("中身が残っている: %v %v", entries, err)
	}
}

func TestJobsPerRecording(t *testing.T) {
	m, err := New(t.TempDir(), Tools{}, "", nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(Request{RecordedID: 1, VideoFileID: 1, Follow: true}); err == nil {
		t.Fatal("録画を追いかけられないときは、追いかけるジョブを断る")
	}
	if len(m.List()) != 0 {
		t.Fatal("断ったジョブは残さない")
	}
}
