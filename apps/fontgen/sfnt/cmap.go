package sfnt

import (
	"encoding/binary"
	"errors"
	"sort"
)

// CharMap は文字からグリフの番号への対応（cmap の Unicode のサブテーブル）
func (f *Font) CharMap() (map[rune]uint16, error) {
	cmap := f.Tables["cmap"]
	if len(cmap) < 4 {
		return nil, errors.New("sfnt: truncated cmap")
	}
	n := int(binary.BigEndian.Uint16(cmap[2:]))
	// 全角以外も含む format 12 を優先し、なければ BMP の format 4 を使う
	best, bestRank := -1, 0
	for i := range n {
		rec := cmap[4+8*i:]
		if len(rec) < 8 {
			return nil, errors.New("sfnt: truncated cmap")
		}
		platform, encoding := binary.BigEndian.Uint16(rec), binary.BigEndian.Uint16(rec[2:])
		off := int(binary.BigEndian.Uint32(rec[4:]))
		if off+2 > len(cmap) {
			continue
		}
		format := binary.BigEndian.Uint16(cmap[off:])
		rank := 0
		switch {
		case format == 12 && (platform == 0 || platform == 3 && encoding == 10):
			rank = 2
		case format == 4 && (platform == 0 || platform == 3 && encoding == 1):
			rank = 1
		}
		if rank > bestRank {
			best, bestRank = off, rank
		}
	}
	if best < 0 {
		return nil, errors.New("sfnt: no Unicode cmap subtable")
	}
	if bestRank == 2 {
		return parseCmap12(cmap[best:])
	}
	return parseCmap4(cmap[best:])
}

func parseCmap4(b []byte) (map[rune]uint16, error) {
	if len(b) < 14 {
		return nil, errors.New("sfnt: truncated cmap format 4")
	}
	segs := int(binary.BigEndian.Uint16(b[6:])) / 2
	if len(b) < 16+8*segs {
		return nil, errors.New("sfnt: truncated cmap format 4")
	}
	ends, starts := b[14:], b[16+2*segs:]
	deltas, rangeOffs := b[16+4*segs:], b[16+6*segs:]
	m := map[rune]uint16{}
	for s := range segs {
		end := int(binary.BigEndian.Uint16(ends[2*s:]))
		start := int(binary.BigEndian.Uint16(starts[2*s:]))
		delta := binary.BigEndian.Uint16(deltas[2*s:])
		ro := int(binary.BigEndian.Uint16(rangeOffs[2*s:]))
		for c := start; c <= end && c != 0xFFFF; c++ {
			var gid uint16
			if ro == 0 {
				gid = uint16(c) + delta
			} else {
				// idRangeOffset は、その値の位置からの相対位置で glyphIdArray を指す
				p := 16 + 6*segs + 2*s + ro + 2*(c-start)
				if p+2 > len(b) {
					return nil, errors.New("sfnt: cmap format 4 out of range")
				}
				gid = binary.BigEndian.Uint16(b[p:])
				if gid != 0 {
					gid += delta
				}
			}
			if gid != 0 {
				m[rune(c)] = gid
			}
		}
	}
	return m, nil
}

func parseCmap12(b []byte) (map[rune]uint16, error) {
	if len(b) < 16 {
		return nil, errors.New("sfnt: truncated cmap format 12")
	}
	groups := int(binary.BigEndian.Uint32(b[12:]))
	if len(b) < 16+12*groups {
		return nil, errors.New("sfnt: truncated cmap format 12")
	}
	m := map[rune]uint16{}
	for g := range groups {
		rec := b[16+12*g:]
		start, end := binary.BigEndian.Uint32(rec), binary.BigEndian.Uint32(rec[4:])
		gid := binary.BigEndian.Uint32(rec[8:])
		if end < start || end-start > 0x10FFFF {
			return nil, errors.New("sfnt: bad cmap format 12 group")
		}
		for c := start; c <= end; c++ {
			if id := gid + (c - start); id != 0 {
				m[rune(c)] = uint16(id)
			}
		}
	}
	return m, nil
}

// encodeCmap は cmap を作る。BMP は format 4（Windows の Unicode BMP）、
// BMP の外の文字があれば format 12（Windows の Unicode 全体）も入れる
func encodeCmap(m map[rune]uint16) []byte {
	chars := make([]rune, 0, len(m))
	for c := range m {
		chars = append(chars, c)
	}
	sort.Slice(chars, func(i, j int) bool { return chars[i] < chars[j] })

	// 文字も番号も 1 つずつ増えていく区間にまとめる
	type run struct {
		start, end rune
		gid        uint16
	}
	var runs []run
	for _, c := range chars {
		gid := m[c]
		if n := len(runs); n > 0 && runs[n-1].end+1 == c && runs[n-1].gid+uint16(c-runs[n-1].start) == gid {
			runs[n-1].end = c
			continue
		}
		runs = append(runs, run{c, c, gid})
	}

	var bmp []run
	hasSupplementary := false
	for _, r := range runs {
		if r.start > 0xFFFF {
			hasSupplementary = true
			continue
		}
		if r.end > 0xFFFF {
			hasSupplementary = true
			r.end = 0xFFFF
		}
		if r.end == 0xFFFF {
			r.end = 0xFFFE // 0xFFFF は終わりの印の区間に使う
		}
		if r.start <= r.end {
			bmp = append(bmp, r)
		}
	}

	// format 4: idDelta で番号を出す（区間ごとに番号が 1 つずつ増えるので glyphIdArray は要らない）
	var f4 writer
	segs := len(bmp) + 1
	entrySelector := 0
	for 1<<(entrySelector+1) <= segs {
		entrySelector++
	}
	searchRange := 2 * (1 << entrySelector)
	f4.u16(4)
	f4.u16(uint16(16 + 8*segs))
	f4.u16(0) // language
	f4.u16(uint16(2 * segs))
	f4.u16(uint16(searchRange))
	f4.u16(uint16(entrySelector))
	f4.u16(uint16(2*segs - searchRange))
	for _, r := range bmp {
		f4.u16(uint16(r.end))
	}
	f4.u16(0xFFFF)
	f4.u16(0) // reservedPad
	for _, r := range bmp {
		f4.u16(uint16(r.start))
	}
	f4.u16(0xFFFF)
	for _, r := range bmp {
		f4.u16(r.gid - uint16(r.start))
	}
	f4.u16(1)
	for range segs {
		f4.u16(0) // idRangeOffset
	}

	var w writer
	tables := 1
	if hasSupplementary {
		tables = 2
	}
	w.u16(0)
	w.u16(uint16(tables))
	w.u16(3)
	w.u16(1)
	w.u32(uint32(4 + 8*tables))
	if hasSupplementary {
		w.u16(3)
		w.u16(10)
		w.u32(uint32(4 + 8*tables + len(f4.b)))
	}
	w.b = append(w.b, f4.b...)
	if hasSupplementary {
		w.u16(12)
		w.u16(0)
		w.u32(uint32(16 + 12*len(runs)))
		w.u32(0) // language
		w.u32(uint32(len(runs)))
		for _, r := range runs {
			w.u32(uint32(r.start))
			w.u32(uint32(r.end))
			w.u32(uint32(r.gid))
		}
	}
	return w.b
}
