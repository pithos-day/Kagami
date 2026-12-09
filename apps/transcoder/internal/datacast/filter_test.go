package datacast

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/pithos-day/kagami/apps/transcoder/internal/mpegts"
)

// section は table_id と本体から、section_length と CRC を付けたセクションを作る
func section(tableID byte, body []byte) []byte {
	s := []byte{tableID, 0xb0, 0}
	s = append(s, body...)
	length := len(s) - 3 + 4
	s[1] |= byte(length >> 8 & 0x0f)
	s[2] = byte(length)
	return binary.BigEndian.AppendUint32(s, crc32MPEG2(s))
}

func patSection(pmtPID int) []byte {
	return section(0x00, []byte{
		0x7f, 0xe1, 0xc1, 0x00, 0x00, // transport_stream_id, version, section_number, last_section_number
		0x00, 0x00, 0xe0, 0x10, // NIT
		0x04, 0x00, 0xe0 | byte(pmtPID>>8), byte(pmtPID),
	})
}

type es struct {
	streamType byte
	pid        int
	infoLength int
}

func pmtSection(pcrPID int, streams []es) []byte {
	body := []byte{0x04, 0x00, 0xc1, 0x00, 0x00, 0xe0 | byte(pcrPID>>8), byte(pcrPID), 0xf0, 0x00}
	for _, e := range streams {
		body = append(body, e.streamType, 0xe0|byte(e.pid>>8), byte(e.pid), 0xf0|byte(e.infoLength>>8), byte(e.infoLength))
		body = append(body, bytes.Repeat([]byte{0x52}, e.infoLength)...)
	}
	return section(0x02, body)
}

// sectionPackets はセクションを pid のパケットに分ける。cc は続きの continuity_counter
func sectionPackets(pid int, s []byte, cc *byte) [][]byte {
	data := append([]byte{0}, s...) // pointer_field
	var out [][]byte
	for first := true; len(data) > 0; first = false {
		p := make([]byte, mpegts.PacketSize)
		p[0] = mpegts.SyncByte
		p[1] = byte(pid >> 8 & 0x1f)
		if first {
			p[1] |= 0x40
		}
		p[2] = byte(pid)
		p[3] = 0x10 | *cc
		*cc = (*cc + 1) & 0x0f
		n := copy(p[4:], data)
		for i := 4 + n; i < len(p); i++ {
			p[i] = 0xff
		}
		data = data[n:]
		out = append(out, p)
	}
	return out
}

// payloadPacket はペイロードだけのパケット
func payloadPacket(pid int, fill byte) []byte {
	p := bytes.Repeat([]byte{fill}, mpegts.PacketSize)
	p[0], p[1], p[2], p[3] = mpegts.SyncByte, byte(pid>>8), byte(pid), 0x10
	return p
}

// pcrPacket は PCR とペイロードを持つパケット
func pcrPacket(pid int) []byte {
	p := payloadPacket(pid, 0xaa)
	p[1] |= 0x40
	p[3] = 0x30
	p[4] = 7
	p[5] = 0x10 | 0x40 // PCR_flag と random_access_indicator
	copy(p[6:12], []byte{1, 2, 3, 4, 5, 6})
	return p
}

func pids(b []byte) []int {
	var out []int
	for i := 0; i+mpegts.PacketSize <= len(b); i += mpegts.PacketSize {
		out = append(out, mpegts.PID(b[i:]))
	}
	return out
}

func run(t *testing.T, packets [][]byte, chunk int) []byte {
	t.Helper()
	var out []byte
	f := NewFilter(func(b, _ []byte) { out = append(out, b...) })
	all := bytes.Join(packets, nil)
	for len(all) > 0 {
		n := min(chunk, len(all))
		f.Write(all[:n])
		all = all[n:]
	}
	return out
}

func TestFilterKeepsSIAndDataAndDropsAV(t *testing.T) {
	var cc0, cc1 byte
	// データ放送の ES を多く載せ、PMT が 2 パケットにまたがるようにする
	streams := []es{{0x02, 0x100, 0}, {0x0f, 0x110, 0}}
	for i := range 8 {
		streams = append(streams, es{0x0d, 0x140 + i, 20})
	}
	pmt := pmtSection(0x1ff, streams)
	if len(pmt) <= mpegts.PacketSize-5 {
		t.Fatalf("PMT がパケットに収まってしまう: %d", len(pmt))
	}
	var packets [][]byte
	packets = append(packets, sectionPackets(0, patSection(0x1f0), &cc0)...)
	packets = append(packets, sectionPackets(0x1f0, pmt, &cc1)...)
	packets = append(packets,
		payloadPacket(0x100, 1), // 映像
		payloadPacket(0x110, 2), // 音声
		payloadPacket(0x147, 3), // 2 つ目のパケットの PMT に載ったデータ放送
		payloadPacket(0x012, 4), // EIT
		payloadPacket(0x014, 5), // TOT
		payloadPacket(0x123, 6), // PMT にない PID
		pcrPacket(0x1ff),
		payloadPacket(0x1ff, 7), // PCR のない PCR_PID のパケット
	)
	// パケットの区切りとずれた大きさで書く
	for _, chunk := range []int{mpegts.PacketSize, 100, 1000, 7} {
		out := run(t, packets, chunk)
		got := pids(out)
		want := []int{0, 0x1f0, 0x1f0, 0x147, 0x012, 0x014, 0x1ff}
		if !equal(got, want) {
			t.Fatalf("chunk %d: PID が %x、want %x", chunk, got, want)
		}
		pcr := out[len(out)-mpegts.PacketSize:]
		if pcr[3]>>4&0x3 != 2 || pcr[1]&0x40 != 0 || pcr[4] != 183 || pcr[5] != 0x10 {
			t.Fatalf("PCR のパケットがアダプテーションフィールドだけになっていない: % x", pcr[:8])
		}
		if !bytes.Equal(pcr[6:12], []byte{1, 2, 3, 4, 5, 6}) || pcr[12] != 0xff || pcr[187] != 0xff {
			t.Fatalf("PCR が残っていない: % x", pcr[:16])
		}
	}
}

func TestFilterFollowsPMTChange(t *testing.T) {
	var cc0, cc1 byte
	var packets [][]byte
	packets = append(packets, sectionPackets(0, patSection(0x1f0), &cc0)...)
	packets = append(packets, sectionPackets(0x1f0, pmtSection(0x100, []es{{0x0d, 0x140, 0}}), &cc1)...)
	packets = append(packets, payloadPacket(0x140, 1), payloadPacket(0x160, 2))
	packets = append(packets, sectionPackets(0x1f0, pmtSection(0x100, []es{{0x0d, 0x160, 0}}), &cc1)...)
	packets = append(packets, payloadPacket(0x140, 3), payloadPacket(0x160, 4))
	got := pids(run(t, packets, 4096))
	want := []int{0, 0x1f0, 0x140, 0x1f0, 0x160}
	if !equal(got, want) {
		t.Fatalf("PID が %x、want %x", got, want)
	}
}

func TestFilterIgnoresBrokenPMT(t *testing.T) {
	var cc0, cc1 byte
	var packets [][]byte
	packets = append(packets, sectionPackets(0, patSection(0x1f0), &cc0)...)
	pmt := pmtSection(0x100, []es{{0x0d, 0x140, 0}})
	pmt[len(pmt)-1] ^= 0xff // CRC を壊す
	packets = append(packets, sectionPackets(0x1f0, pmt, &cc1)...)
	packets = append(packets, payloadPacket(0x140, 1))
	if got := pids(run(t, packets, 4096)); !equal(got, []int{0, 0x1f0}) {
		t.Fatalf("CRC の壊れた PMT を読んだ: %x", got)
	}
}

func TestSectionReaderDropsOnContinuityGap(t *testing.T) {
	var cc byte
	streams := []es{}
	for i := range 12 {
		streams = append(streams, es{0x0d, 0x140 + i, 20})
	}
	packets := sectionPackets(0x1f0, pmtSection(0x100, streams), &cc)
	if len(packets) < 2 {
		t.Fatal("2 パケットにまたがらない")
	}
	r := &sectionReader{}
	r.push(packets[0])
	packets[1][3] = packets[1][3]&0xf0 | (packets[1][3]+1)&0x0f // 1 つ欠けた
	if got := r.push(packets[1]); len(got) != 0 {
		t.Fatalf("欠けたまま組み立てた: %d", len(got))
	}
}

func TestSectionReaderReadsSeveralSectionsInPacket(t *testing.T) {
	a, b := patSection(0x1f0), patSection(0x1f1)
	data := append(append([]byte{0}, a...), b...)
	p := bytes.Repeat([]byte{0xff}, mpegts.PacketSize)
	p[0], p[1], p[2], p[3] = mpegts.SyncByte, 0x40, 0, 0x10
	copy(p[4:], data)
	got := (&sectionReader{}).push(p)
	if len(got) != 2 || !bytes.Equal(got[0], a) || !bytes.Equal(got[1], b) {
		t.Fatalf("セクションが %d 個", len(got))
	}
}

func equal(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestFilterKeepsNoTimeForReplay(t *testing.T) {
	var cc0, cc1 byte
	var packets [][]byte
	packets = append(packets, sectionPackets(0, patSection(0x1f0), &cc0)...)
	packets = append(packets, sectionPackets(0x1f0, pmtSection(0x1ff, []es{{0x0d, 0x140, 0}}), &cc1)...)
	packets = append(packets, payloadPacket(0x140, 1), payloadPacket(0x014, 2), pcrPacket(0x1ff), payloadPacket(0x012, 3))
	var out, keep []byte
	f := NewFilter(func(o, k []byte) {
		out = append(out, o...)
		keep = append(keep, k...)
	})
	f.Write(bytes.Join(packets, nil))
	if got, want := pids(out), []int{0, 0x1f0, 0x140, 0x014, 0x1ff, 0x012}; !equal(got, want) {
		t.Fatalf("out の PID が %x、want %x", got, want)
	}
	// 渡し直すと時計が戻るので、TOT と PCR は除く
	if got, want := pids(keep), []int{0, 0x1f0, 0x140, 0x012}; !equal(got, want) {
		t.Fatalf("keep の PID が %x、want %x", got, want)
	}
}
