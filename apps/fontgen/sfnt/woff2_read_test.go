package sfnt

import (
	"bytes"

	"github.com/andybalholm/brotli"
)

// readWOFF2 は WOFF2 を読んで、テーブルごとのバイト列を返す（null transform のものだけ。テスト用）
func readWOFF2(b []byte) (map[string][]byte, error) {
	r := reader{b: b}
	r.bytes(12)
	n := int(r.u16())
	r.bytes(6)
	compressedSize := int(r.u32())
	r.bytes(24)
	type entry struct {
		tag    string
		length uint32
	}
	var entries []entry
	for range n {
		flags := r.u8()
		tag := ""
		if flags&63 == 63 {
			tag = string(r.bytes(4))
		} else {
			tag = woff2KnownTags[flags&63]
		}
		var v uint32
		for {
			c := r.u8()
			v = v<<7 | uint32(c&0x7F)
			if c&0x80 == 0 || r.err != nil {
				break
			}
		}
		entries = append(entries, entry{tag, v})
	}
	if r.err != nil {
		return nil, r.err
	}
	var data bytes.Buffer
	if _, err := data.ReadFrom(brotli.NewReader(bytes.NewReader(b[r.off : r.off+compressedSize]))); err != nil {
		return nil, err
	}
	tables := map[string][]byte{}
	off := 0
	for _, e := range entries {
		tables[e.tag] = data.Bytes()[off : off+int(e.length)]
		off += int(e.length)
	}
	return tables, nil
}
