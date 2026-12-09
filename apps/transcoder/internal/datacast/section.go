package datacast

// sectionReader は 1 つの PID のパケットから PSI のセクションを組み立てる。
// セクションは複数のパケットにまたがることがあり（データ放送の ES が多い PMT など）、1 つのパケットに複数入ることもある
type sectionReader struct {
	buf []byte
	// 前のパケットからの続きを組み立てている
	started bool
	// 続きを受け取るはずの continuity_counter。欠けたら組み立て中のものを捨てる
	nextCC byte
}

// maxSection は PSI のセクションの最大の長さ（section_length は 12 ビットで、PSI では 1021 まで）
const maxSection = 3 + 4093

// push はパケットを読み、組み立て終わった CRC の正しいセクションを返す
func (r *sectionReader) push(p []byte) [][]byte {
	payload := payloadOf(p)
	if payload == nil {
		return nil
	}
	cc := p[3] & 0x0f
	continued := r.started && cc == r.nextCC
	r.nextCC = (cc + 1) & 0x0f

	var out [][]byte
	if p[1]&0x40 != 0 {
		// pointer_field の前は、前のセクションの続き
		pointer := int(payload[0])
		payload = payload[1:]
		if pointer > len(payload) {
			r.reset()
			return nil
		}
		if continued {
			out = r.append(out, payload[:pointer])
		}
		r.reset()
		r.started = true
		out = r.append(out, payload[pointer:])
		return out
	}
	if !continued {
		r.reset()
		return nil
	}
	return r.append(out, payload)
}

// append は組み立て中のセクションに b を足し、終わったセクションを out に足す。残りは次のセクションの始まり
func (r *sectionReader) append(out [][]byte, b []byte) [][]byte {
	r.buf = append(r.buf, b...)
	for {
		if len(r.buf) < 3 || r.buf[0] == 0xff {
			// 0xff はセクションのあとの詰め物
			if len(r.buf) > 0 && r.buf[0] == 0xff {
				r.reset()
			}
			return out
		}
		length := 3 + (int(r.buf[1]&0x0f)<<8 | int(r.buf[2]))
		if length > maxSection || length < 3+4 {
			r.reset()
			return out
		}
		if len(r.buf) < length {
			return out
		}
		s := r.buf[:length]
		if crc32MPEG2(s) == 0 {
			out = append(out, append([]byte(nil), s...))
		}
		r.buf = r.buf[length:]
	}
}

func (r *sectionReader) reset() {
	r.buf = r.buf[:0]
	r.started = false
}

// payloadOf は TS パケットのペイロード（アダプテーションフィールドの後ろ）。なければ nil
func payloadOf(p []byte) []byte {
	switch p[3] >> 4 & 0x3 {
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

var crcTable = func() (t [256]uint32) {
	for i := range t {
		c := uint32(i) << 24
		for range 8 {
			if c&0x80000000 != 0 {
				c = c<<1 ^ 0x04c11db7
			} else {
				c <<= 1
			}
		}
		t[i] = c
	}
	return t
}()

// crc32MPEG2 は MPEG-2 の CRC-32。CRC を含めたセクション全体にかけると 0 になる
func crc32MPEG2(b []byte) uint32 {
	c := uint32(0xffffffff)
	for _, v := range b {
		c = c<<8 ^ crcTable[byte(c>>24)^v]
	}
	return c
}
