package archive

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"math"

	"github.com/pithos-day/kagami/apps/transcoder/internal/mpegts"
)

// Caption は字幕・文字スーパーのデータ 1 つ。T は mp4 の再生位置（秒）、D は aribb24.js の ID3 タグ（base64）。
// ブラウザは aribb24.js の MPEGTSFeeder.feedID3(D, T) に渡す
type Caption struct {
	T float64 `json:"t"`
	D string  `json:"d"`
}

const pcrHz = 90000

// readCaptions は ffmpeg が字幕のデータだけを書き出した TS から、PES ごとのデータと PTS を取り出す。
// ffmpeg は mp4 と同じ時間軸で書き出すので、PTS（-muxdelay 0）がそのまま mp4 の再生位置になる
func readCaptions(r io.Reader) ([]Caption, error) {
	var (
		captions []Caption
		pes      []byte
		pesPID   = -1
	)
	flush := func() {
		if c, ok := parsePES(pes); ok {
			captions = append(captions, c)
		}
		pes = pes[:0]
	}
	buf := make([]byte, mpegts.PacketSize)
	for {
		if _, err := io.ReadFull(r, buf); err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				break
			}
			return nil, err
		}
		if buf[0] != mpegts.SyncByte {
			continue
		}
		pid := mpegts.PID(buf)
		// PAT と PMT（ffmpeg は 0x1000 に置く）などは飛ばし、PES が始まった PID だけを集める
		data := payload(buf)
		if data == nil {
			continue
		}
		start := buf[1]&0x40 != 0
		if start && len(data) >= 3 && data[0] == 0 && data[1] == 0 && data[2] == 1 {
			if pesPID == pid {
				flush()
			}
			pesPID = pid
			pes = append(pes, data...)
			continue
		}
		if pid == pesPID && !start {
			pes = append(pes, data...)
		}
	}
	if pesPID >= 0 {
		flush()
	}
	return captions, nil
}

// parsePES は PES の PTS（秒）とデータを取り出す
func parsePES(b []byte) (Caption, bool) {
	if len(b) < 9 || b[0] != 0 || b[1] != 0 || b[2] != 1 {
		return Caption{}, false
	}
	headerLength := int(b[8])
	if b[7]&0x80 == 0 || len(b) < 14 || 9+headerLength > len(b) {
		return Caption{}, false
	}
	pts := int64(b[9]>>1&0x07)<<30 | int64(b[10])<<22 | int64(b[11]>>1)<<15 | int64(b[12])<<7 | int64(b[13]>>1)
	data := b[9+headerLength:]
	// PES_packet_length があれば、その長さまでにする（パケットの詰め物を除く）
	if length := int(b[4])<<8 | int(b[5]); length > 0 && 6+length <= len(b) {
		data = b[9+headerLength : 6+length]
	}
	if len(data) == 0 {
		return Caption{}, false
	}
	t := float64(pts) / pcrHz
	return Caption{T: math.Round(t*1000) / 1000, D: base64.StdEncoding.EncodeToString(data)}, true
}

func writeCaptions(w io.Writer, captions []Caption) error {
	if captions == nil {
		captions = []Caption{}
	}
	return json.NewEncoder(w).Encode(captions)
}
