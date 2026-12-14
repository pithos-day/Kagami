package mpegts

import (
	"bufio"
	"io"
)

// PTSHz は PTS の 1 秒あたりの数
const PTSHz = 90000

// FirstVideoPTS は r の TS で最初に PTS の付いた映像の PES の PTS（秒）。見つからなければ false。
// 映像の PES は stream_id が 0xE0〜0xEF のもの。PID は見ない（ffmpeg の出力は映像が 1 本だけ）
func FirstVideoPTS(r io.Reader) (float64, bool) {
	br := bufio.NewReaderSize(r, 64*PacketSize)
	p := make([]byte, PacketSize)
	for {
		if _, err := io.ReadFull(br, p); err != nil {
			return 0, false
		}
		if p[0] != SyncByte || p[1]&0x40 == 0 {
			continue
		}
		off := 4
		if afc := p[3] >> 4 & 3; afc == 2 {
			continue
		} else if afc == 3 {
			off += 1 + int(p[4])
		}
		pes := p[min(off, PacketSize):]
		if len(pes) < 14 || pes[0] != 0 || pes[1] != 0 || pes[2] != 1 || pes[3]&0xf0 != 0xe0 || pes[7]>>6&2 == 0 {
			continue
		}
		b := pes[9:14]
		pts := int64(b[0]>>1&7)<<30 | int64(b[1])<<22 | int64(b[2]>>1)<<15 | int64(b[3])<<7 | int64(b[4]>>1)
		return float64(pts) / PTSHz, true
	}
}
