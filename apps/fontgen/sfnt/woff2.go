package sfnt

import (
	"bytes"
	"slices"

	"github.com/andybalholm/brotli"
)

// woff2KnownTags は WOFF2 の表の番号で表せるタグ（W3C WOFF2 5.1 の表）
var woff2KnownTags = []string{
	"cmap", "head", "hhea", "hmtx", "maxp", "name", "OS/2", "post", "cvt ", "fpgm", "glyf", "loca",
	"prep", "CFF ", "VORG", "EBDT", "EBLC", "gasp", "hdmx", "kern", "LTSH", "PCLT", "VDMX", "vhea",
	"vmtx", "BASE", "GDEF", "GPOS", "GSUB", "EBSC", "JSTF", "MATH", "CBDT", "CBLC", "COLR", "CPAL",
	"SVG ", "sbix", "acnt", "avar", "bdat", "bloc", "bsln", "cvar", "fdsc", "feat", "fmtx", "fvar",
	"gvar", "hsty", "just", "lcar", "mort", "morx", "opbd", "prop", "trak", "Zapf", "Silf", "Glat",
	"Gloc", "Feat", "Sill",
}

// WOFF2 はフォントを WOFF2 にする。
// glyf と loca は変換しない（null transform。変換版 3）で、全体を Brotli で圧縮する。
// glyf の変換をする場合より少し大きくなるが、どのブラウザでも読める
func (f *Font) WOFF2() ([]byte, error) {
	tags := f.sortedTags()
	// loca は glyf のすぐ後ろに置く決まり
	if i := slices.Index(tags, "loca"); i >= 0 && slices.Contains(tags, "glyf") {
		tags = slices.Delete(tags, i, i+1)
		g := slices.Index(tags, "glyf")
		tags = slices.Insert(tags, g+1, "loca")
	}

	var dir writer
	var stream bytes.Buffer
	sfntSize := 12 + 16*len(tags)
	// head の checkSumAdjustment は、元の sfnt に戻したときのものを入れておく
	sfnt, err := Parse(f.Bytes())
	if err != nil {
		return nil, err
	}
	for _, tag := range tags {
		data := sfnt.Tables[tag]
		flags := byte(63)
		if i := slices.Index(woff2KnownTags, tag); i >= 0 {
			flags = byte(i)
		}
		if tag == "glyf" || tag == "loca" {
			flags |= 3 << 6 // null transform
		}
		dir.u8(flags)
		if flags&63 == 63 {
			dir.b = append(dir.b, tag...)
		}
		dir.b = appendBase128(dir.b, uint32(len(data)))
		stream.Write(data)
		sfntSize += pad4(len(data))
	}

	var compressed bytes.Buffer
	bw := brotli.NewWriterOptions(&compressed, brotli.WriterOptions{Quality: 11, LGWin: 24})
	if _, err := bw.Write(stream.Bytes()); err != nil {
		return nil, err
	}
	if err := bw.Close(); err != nil {
		return nil, err
	}

	const headerSize = 48
	length := headerSize + len(dir.b) + compressed.Len()
	var w writer
	w.b = append(w.b, "wOF2"...)
	w.u32(versionTrueType)
	w.u32(uint32(pad4(length)))
	w.u16(uint16(len(tags)))
	w.u16(0) // reserved
	w.u32(uint32(sfntSize))
	w.u32(uint32(compressed.Len()))
	w.u16(1) // majorVersion
	w.u16(0) // minorVersion
	for range 5 {
		w.u32(0) // metadata と private data はない
	}
	w.b = append(w.b, dir.b...)
	w.b = append(w.b, compressed.Bytes()...)
	for len(w.b)%4 != 0 {
		w.b = append(w.b, 0)
	}
	return w.b, nil
}

// appendBase128 は WOFF2 の UIntBase128（7 ビットずつ、上位から、続きの印は最上位ビット）
func appendBase128(b []byte, v uint32) []byte {
	var tmp [5]byte
	n := 0
	for {
		tmp[4-n] = byte(v & 0x7F)
		v >>= 7
		n++
		if v == 0 {
			break
		}
	}
	for i := 5 - n; i < 4; i++ {
		tmp[i] |= 0x80
	}
	return append(b, tmp[5-n:]...)
}
