package archive

import "github.com/pithos-day/kagami/apps/transcoder/internal/mpegts"

const patPID = 0

// tsStats は通り過ぎる TS を数える。スクランブルが解除されていないパケットの数と、
// PMT に載った音声の数（二か国語や副音声があるか）を調べる
type tsStats struct {
	packets   int64
	scrambled int64
	// PMT に載った音声の数の最大
	maxAudio int

	pmtPID int
	rest   []byte
}

func newTSStats() *tsStats { return &tsStats{pmtPID: -1} }

func (s *tsStats) Write(b []byte) (int, error) {
	n := len(b)
	if len(s.rest) > 0 {
		need := mpegts.PacketSize - len(s.rest)
		if len(b) < need {
			s.rest = append(s.rest, b...)
			return n, nil
		}
		s.packet(append(s.rest, b[:need]...))
		s.rest = s.rest[:0]
		b = b[need:]
	}
	for len(b) >= mpegts.PacketSize {
		if b[0] != mpegts.SyncByte {
			// 同期がずれたら次の同期バイトまで読み飛ばす
			b = b[1:]
			continue
		}
		s.packet(b[:mpegts.PacketSize])
		b = b[mpegts.PacketSize:]
	}
	s.rest = append(s.rest[:0], b...)
	return n, nil
}

func (s *tsStats) packet(p []byte) {
	if p[0] != mpegts.SyncByte {
		return
	}
	pid := mpegts.PID(p)
	if pid == mpegts.NullPID {
		return
	}
	s.packets++
	if mpegts.Scrambled(p) {
		s.scrambled++
		return
	}
	if p[1]&0x40 == 0 || (pid != patPID && pid != s.pmtPID) {
		return
	}
	section := payload(p)
	if len(section) < 1 {
		return
	}
	// pointer_field の先からセクションが始まる
	pointer := int(section[0])
	if 1+pointer >= len(section) {
		return
	}
	section = section[1+pointer:]
	if pid == patPID {
		s.pmtPID = firstPMTPID(section)
		return
	}
	if audio := countAudio(section); audio > s.maxAudio {
		s.maxAudio = audio
	}
}

// payload は TS パケットのペイロード（アダプテーションフィールドの後ろ）
func payload(p []byte) []byte {
	control := p[3] >> 4 & 0x3
	switch control {
	case 1:
		return p[4:]
	case 3:
		start := 5 + int(p[4])
		if start >= len(p) {
			return nil
		}
		return p[start:]
	}
	return nil
}

// firstPMTPID は PAT の最初の番組（NIT を除く）の PMT の PID。見つからなければ -1
func firstPMTPID(s []byte) int {
	if len(s) < 8 || s[0] != 0x00 {
		return -1
	}
	length := int(s[1]&0x0f)<<8 | int(s[2])
	end := min(3+length-4, len(s)) // CRC を除く
	for i := 8; i+4 <= end; i += 4 {
		program := int(s[i])<<8 | int(s[i+1])
		if program != 0 {
			return int(s[i+2]&0x1f)<<8 | int(s[i+3])
		}
	}
	return -1
}

// countAudio は PMT に載った音声（AAC）の数を数える
func countAudio(s []byte) int {
	if len(s) < 12 || s[0] != 0x02 {
		return 0
	}
	length := int(s[1]&0x0f)<<8 | int(s[2])
	end := min(3+length-4, len(s))
	infoLength := int(s[10]&0x0f)<<8 | int(s[11])
	audio := 0
	for i := 12 + infoLength; i+5 <= end; {
		streamType := s[i]
		esInfoLength := int(s[i+3]&0x0f)<<8 | int(s[i+4])
		// 0x0f は ADTS、0x11 は LATM の AAC
		if streamType == 0x0f || streamType == 0x11 {
			audio++
		}
		i += 5 + esInfoLength
	}
	return audio
}

// scrambledOverOnePercent は、スクランブルが解除されていないパケットが 1% を超えるとき true。
// B-CAS カードが読めないまま録画すると、ほとんどのパケットが暗号のまま残る
func (s *tsStats) scrambledOverOnePercent() bool {
	return s.packets > 0 && s.scrambled*100 > s.packets
}
