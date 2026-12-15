package sfnt

import (
	"encoding/binary"
	"fmt"
	"sort"
)

// subsetTables は subset に残すテーブルのうち、中身をそのまま写すもの。
// グリフの番号に依存するテーブル（GSUB・GPOS・kern・vmtx など）は落とす。
// DSIG は中身が変わると合わなくなるので落とす
var subsetTables = []string{"OS/2", "cvt ", "fpgm", "gasp", "name", "prep"}

// Subsetter は、1 つのフォントから文字の集まりごとの subset を作る（グリフを読むのは最初の 1 回だけ）
type Subsetter struct {
	font     *Font
	charMap  map[rune]uint16
	glyphs   []Glyph
	advances []int
}

// NewSubsetter はフォントのグリフと cmap を読んでおく
func NewSubsetter(f *Font) (*Subsetter, error) {
	charMap, err := f.CharMap()
	if err != nil {
		return nil, err
	}
	glyphs, err := f.Glyphs()
	if err != nil {
		return nil, err
	}
	return &Subsetter{font: f, charMap: charMap, glyphs: glyphs, advances: f.Advances()}, nil
}

// Covered は、chars のうちフォントにある文字を並べて返す
func (s *Subsetter) Covered(chars []rune) []rune {
	var out []rune
	for _, c := range chars {
		if _, ok := s.charMap[c]; ok {
			out = append(out, c)
		}
	}
	return out
}

// Subset は、chars の文字のグリフ（と .notdef、複合グリフの部品）だけを残したフォントを作る。
// グリフの番号は振り直す。フォントにない文字は無視する
func (s *Subsetter) Subset(chars []rune) (*Font, error) {
	sorted := append([]rune(nil), chars...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })

	newID := map[uint16]uint16{0: 0}
	order := []uint16{0}
	var add func(gid uint16, depth int) error
	add = func(gid uint16, depth int) error {
		if int(gid) >= len(s.glyphs) {
			return fmt.Errorf("sfnt: glyph %d out of range", gid)
		}
		if depth > 16 {
			return fmt.Errorf("sfnt: composite glyph %d nests too deep", gid)
		}
		if _, ok := newID[gid]; !ok {
			newID[gid] = uint16(len(order))
			order = append(order, gid)
		}
		if g := &s.glyphs[gid]; g.IsComposite() {
			deps, err := g.components()
			if err != nil {
				return err
			}
			for _, d := range deps {
				if err := add(d, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}

	charMap := map[rune]uint16{}
	for _, c := range sorted {
		gid, ok := s.charMap[c]
		if !ok {
			continue
		}
		if err := add(gid, 0); err != nil {
			return nil, err
		}
		charMap[c] = newID[gid]
	}

	glyphs := make([]Glyph, len(order))
	advances := make([]int, len(order))
	for i, gid := range order {
		g := s.glyphs[gid]
		if g.IsComposite() {
			g.Composite = append([]byte(nil), g.Composite...)
			if err := g.eachComponent(func(off int) {
				old := binary.BigEndian.Uint16(g.Composite[off:])
				binary.BigEndian.PutUint16(g.Composite[off:], newID[old])
			}); err != nil {
				return nil, err
			}
		}
		glyphs[i] = g
		advances[i] = s.advances[gid]
	}

	src := s.font.Tables
	out := &Font{Tables: map[string][]byte{}}
	for _, tag := range subsetTables {
		if t, ok := src[tag]; ok {
			out.Tables[tag] = append([]byte(nil), t...)
		}
	}
	for _, tag := range []string{"head", "hhea", "maxp"} {
		out.Tables[tag] = append([]byte(nil), src[tag]...)
	}
	out.Tables["cmap"] = encodeCmap(charMap)
	// post はグリフ名を持たない version 3 にする（名前の表はグリフの番号に依存する）
	if post, ok := src["post"]; ok && len(post) >= 32 {
		p := append([]byte(nil), post[:32]...)
		binary.BigEndian.PutUint32(p, 0x00030000)
		out.Tables["post"] = p
	}
	if os2 := out.Tables["OS/2"]; len(os2) >= 68 && len(sorted) > 0 {
		first, last := rune(0xFFFF), rune(0)
		for c := range charMap {
			first, last = min(first, c), max(last, c)
		}
		binary.BigEndian.PutUint16(os2[64:], uint16(min(first, 0xFFFF)))
		binary.BigEndian.PutUint16(os2[66:], uint16(min(last, 0xFFFF)))
	}
	out.Tables["hmtx"] = nil
	out.Tables["glyf"] = nil
	out.Tables["loca"] = nil
	if err := out.SetGlyphs(glyphs, advances); err != nil {
		return nil, err
	}
	return out, nil
}
