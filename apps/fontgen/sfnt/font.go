// Package sfnt は、TrueType のフォント（glyf の輪郭を持つ sfnt）を読み書きする。
//
// できること: テーブルの読み書き、glyf のグリフの読み書き（Glyphs / SetGlyphs）、
// 文字で選んだグリフだけを残す subset（Subset）、WOFF2 の書き出し（WOFF2）。
// このパッケージは Kagami に依存しない（将来は別のライブラリに分ける）。
package sfnt

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
)

// Font は sfnt のテーブルの集まり。テーブルの中身はそのままのバイト列で持つ
type Font struct {
	// Tables はタグ（"glyf" など 4 文字）ごとのテーブル
	Tables map[string][]byte
}

const (
	versionTrueType = 0x00010000
	// head の checkSumAdjustment を求めるときの定数
	checksumMagic = 0xB1B0AFBA
)

// Parse は TrueType の sfnt を読む。TrueType Collection や CFF のフォントは受け付けない
func Parse(b []byte) (*Font, error) {
	if len(b) < 12 {
		return nil, errors.New("sfnt: too short")
	}
	if v := binary.BigEndian.Uint32(b); v != versionTrueType && v != 0x74727565 /* 'true' */ {
		return nil, fmt.Errorf("sfnt: unsupported version %#x", v)
	}
	n := int(binary.BigEndian.Uint16(b[4:]))
	if len(b) < 12+16*n {
		return nil, errors.New("sfnt: truncated table directory")
	}
	f := &Font{Tables: make(map[string][]byte, n)}
	for i := range n {
		rec := b[12+16*i:]
		tag := string(rec[:4])
		off := binary.BigEndian.Uint32(rec[8:])
		length := binary.BigEndian.Uint32(rec[12:])
		if uint64(off)+uint64(length) > uint64(len(b)) {
			return nil, fmt.Errorf("sfnt: table %q out of range", tag)
		}
		f.Tables[tag] = b[off : off+length : off+length]
	}
	for _, tag := range []string{"head", "maxp", "hhea", "hmtx", "glyf", "loca", "cmap"} {
		if _, ok := f.Tables[tag]; !ok {
			return nil, fmt.Errorf("sfnt: missing %q table", tag)
		}
	}
	if len(f.Tables["head"]) < 54 || len(f.Tables["maxp"]) < 6 || len(f.Tables["hhea"]) < 36 {
		return nil, errors.New("sfnt: truncated head, maxp or hhea")
	}
	return f, nil
}

// UnitsPerEm は 1em の大きさ（フォントの座標の単位）
func (f *Font) UnitsPerEm() int {
	return int(binary.BigEndian.Uint16(f.Tables["head"][18:]))
}

// NumGlyphs はグリフの数
func (f *Font) NumGlyphs() int {
	return int(binary.BigEndian.Uint16(f.Tables["maxp"][4:]))
}

// sortedTags はタグを sfnt の決まり（バイト順）に並べる
func (f *Font) sortedTags() []string {
	tags := make([]string, 0, len(f.Tables))
	for tag := range f.Tables {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	return tags
}

func pad4(n int) int { return (n + 3) &^ 3 }

// checksum は sfnt のテーブルのチェックサム（4 バイトずつの和。端は 0 で埋める）
func checksum(b []byte) uint32 {
	var sum uint32
	for i := 0; i < len(b); i += 4 {
		var w [4]byte
		copy(w[:], b[i:])
		sum += binary.BigEndian.Uint32(w[:])
	}
	return sum
}

// Bytes は sfnt のバイト列を作る。チェックサムと head の checkSumAdjustment も入れる
func (f *Font) Bytes() []byte {
	tags := f.sortedTags()
	n := len(tags)
	size := 12 + 16*n
	for _, tag := range tags {
		size += pad4(len(f.Tables[tag]))
	}
	b := make([]byte, size)
	binary.BigEndian.PutUint32(b, versionTrueType)
	binary.BigEndian.PutUint16(b[4:], uint16(n))
	// searchRange などは、テーブルの数以下で最大の 2 のべき乗から決まる
	entrySelector := 0
	for 1<<(entrySelector+1) <= n {
		entrySelector++
	}
	searchRange := (1 << entrySelector) * 16
	binary.BigEndian.PutUint16(b[6:], uint16(searchRange))
	binary.BigEndian.PutUint16(b[8:], uint16(entrySelector))
	binary.BigEndian.PutUint16(b[10:], uint16(n*16-searchRange))

	off := 12 + 16*n
	headOff := -1
	for i, tag := range tags {
		data := f.Tables[tag]
		if tag == "head" {
			headOff = off
			// checkSumAdjustment は 0 にしてから全体のチェックサムを取る
			data = append([]byte(nil), data...)
			binary.BigEndian.PutUint32(data[8:], 0)
		}
		copy(b[off:], data)
		rec := b[12+16*i:]
		copy(rec, tag)
		binary.BigEndian.PutUint32(rec[4:], checksum(data))
		binary.BigEndian.PutUint32(rec[8:], uint32(off))
		binary.BigEndian.PutUint32(rec[12:], uint32(len(data)))
		off += pad4(len(data))
	}
	if headOff >= 0 {
		binary.BigEndian.PutUint32(b[headOff+8:], checksumMagic-checksum(b))
	}
	return b
}

// Advances は各グリフの文字送り（hmtx）
func (f *Font) Advances() []int {
	n := f.NumGlyphs()
	hmtx := f.Tables["hmtx"]
	metrics := int(binary.BigEndian.Uint16(f.Tables["hhea"][34:]))
	adv := make([]int, n)
	last := 0
	for i := range n {
		if i < metrics && 4*i+2 <= len(hmtx) {
			last = int(binary.BigEndian.Uint16(hmtx[4*i:]))
		}
		adv[i] = last
	}
	return adv
}
