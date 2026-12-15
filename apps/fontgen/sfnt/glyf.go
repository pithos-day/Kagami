package sfnt

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// Point は glyf の輪郭の点（フォントの単位）。OnCurve が false の点は 2 次ベジェの制御点
type Point struct {
	X, Y    int
	OnCurve bool
}

// Glyph は glyf の 1 つのグリフ。
// 単純なグリフは Contours に輪郭を持つ。複合グリフ（ほかのグリフを組み合わせたもの）は Composite に
// glyf の中身（ヘッダーより後ろ）をそのまま持ち、輪郭は持たない。どちらも空なら形のないグリフ（空白など）
type Glyph struct {
	Contours [][]Point
	// Instructions は単純なグリフのヒンティングの命令
	Instructions []byte
	// Composite は複合グリフの部品の並び（glyf のヘッダーの後ろ）
	Composite []byte
	// compositeBounds は複合グリフの外接矩形（輪郭を持たないので元の値を引き継ぐ）
	compositeBounds [4]int16
}

const (
	flagOnCurve  = 0x01
	flagXShort   = 0x02
	flagYShort   = 0x04
	flagRepeat   = 0x08
	flagXSameOrP = 0x10
	flagYSameOrP = 0x20

	compArgsAreWords   = 0x0001
	compHaveScale      = 0x0008
	compMoreComponents = 0x0020
	compHaveXYScale    = 0x0040
	compHave2x2        = 0x0080
)

// IsComposite は複合グリフか
func (g *Glyph) IsComposite() bool { return g.Composite != nil }

// bounds は外接矩形。形がなければ ok は false
func (g *Glyph) bounds() (b [4]int16, ok bool) {
	if g.IsComposite() {
		return g.compositeBounds, true
	}
	xMin, yMin, xMax, yMax := math.MaxInt, math.MaxInt, math.MinInt, math.MinInt
	for _, c := range g.Contours {
		for _, p := range c {
			xMin, yMin = min(xMin, p.X), min(yMin, p.Y)
			xMax, yMax = max(xMax, p.X), max(yMax, p.Y)
		}
	}
	if xMin > xMax {
		return b, false
	}
	return [4]int16{int16(xMin), int16(yMin), int16(xMax), int16(yMax)}, true
}

// glyphOffsets は loca から、グリフごとの glyf の中の位置を読む（numGlyphs+1 個）
func (f *Font) glyphOffsets() ([]int, error) {
	n := f.NumGlyphs()
	loca := f.Tables["loca"]
	long := binary.BigEndian.Uint16(f.Tables["head"][50:]) == 1
	offs := make([]int, n+1)
	for i := range n + 1 {
		if long {
			if 4*i+4 > len(loca) {
				return nil, errors.New("sfnt: truncated loca")
			}
			offs[i] = int(binary.BigEndian.Uint32(loca[4*i:]))
		} else {
			if 2*i+2 > len(loca) {
				return nil, errors.New("sfnt: truncated loca")
			}
			offs[i] = 2 * int(binary.BigEndian.Uint16(loca[2*i:]))
		}
	}
	return offs, nil
}

// Glyphs は glyf のすべてのグリフを読む
func (f *Font) Glyphs() ([]Glyph, error) {
	offs, err := f.glyphOffsets()
	if err != nil {
		return nil, err
	}
	glyf := f.Tables["glyf"]
	glyphs := make([]Glyph, len(offs)-1)
	for i := range glyphs {
		start, end := offs[i], offs[i+1]
		if start > end || end > len(glyf) {
			return nil, fmt.Errorf("sfnt: glyph %d out of range", i)
		}
		if start == end {
			continue
		}
		g, err := decodeGlyph(glyf[start:end])
		if err != nil {
			return nil, fmt.Errorf("sfnt: glyph %d: %w", i, err)
		}
		glyphs[i] = g
	}
	return glyphs, nil
}

func decodeGlyph(b []byte) (Glyph, error) {
	if len(b) < 10 {
		return Glyph{}, errors.New("truncated header")
	}
	numContours := int(int16(binary.BigEndian.Uint16(b)))
	if numContours < 0 {
		var g Glyph
		for i := range 4 {
			g.compositeBounds[i] = int16(binary.BigEndian.Uint16(b[2+2*i:]))
		}
		g.Composite = append([]byte(nil), b[10:]...)
		return g, nil
	}
	r := reader{b: b, off: 10}
	ends := make([]int, numContours)
	for i := range ends {
		ends[i] = int(r.u16())
	}
	numPoints := 0
	if numContours > 0 {
		numPoints = ends[numContours-1] + 1
	}
	insLen := int(r.u16())
	instructions := append([]byte(nil), r.bytes(insLen)...)
	flags := make([]byte, 0, numPoints)
	for len(flags) < numPoints {
		fl := r.u8()
		flags = append(flags, fl)
		if fl&flagRepeat != 0 {
			for range int(r.u8()) {
				flags = append(flags, fl)
			}
		}
	}
	flags = flags[:numPoints]
	xs := readCoords(&r, flags, flagXShort, flagXSameOrP)
	ys := readCoords(&r, flags, flagYShort, flagYSameOrP)
	if r.err != nil {
		return Glyph{}, r.err
	}
	g := Glyph{Contours: make([][]Point, numContours), Instructions: instructions}
	start := 0
	for c, end := range ends {
		if end < start-1 || end >= numPoints {
			return Glyph{}, errors.New("bad contour end")
		}
		pts := make([]Point, 0, end-start+1)
		for i := start; i <= end; i++ {
			pts = append(pts, Point{X: xs[i], Y: ys[i], OnCurve: flags[i]&flagOnCurve != 0})
		}
		g.Contours[c] = pts
		start = end + 1
	}
	return g, nil
}

func readCoords(r *reader, flags []byte, short, sameOrPositive byte) []int {
	v := 0
	out := make([]int, len(flags))
	for i, fl := range flags {
		switch {
		case fl&short != 0:
			d := int(r.u8())
			if fl&sameOrPositive == 0 {
				d = -d
			}
			v += d
		case fl&sameOrPositive == 0:
			v += int(int16(r.u16()))
		}
		out[i] = v
	}
	return out
}

// encode は glyf の 1 グリフ分のバイト列を作る。形がなければ空
func (g *Glyph) encode() []byte {
	b, ok := g.bounds()
	if !ok {
		return nil
	}
	w := writer{}
	if g.IsComposite() {
		w.u16(0xFFFF)
	} else {
		w.u16(uint16(len(g.Contours)))
	}
	for _, v := range b {
		w.u16(uint16(v))
	}
	if g.IsComposite() {
		w.b = append(w.b, g.Composite...)
		return w.b
	}
	end := -1
	var pts []Point
	for _, c := range g.Contours {
		end += len(c)
		w.u16(uint16(end))
		pts = append(pts, c...)
	}
	w.u16(uint16(len(g.Instructions)))
	w.b = append(w.b, g.Instructions...)

	flags := make([]byte, len(pts))
	var xs, ys writer
	px, py := 0, 0
	for i, p := range pts {
		var fl byte
		if p.OnCurve {
			fl |= flagOnCurve
		}
		fl |= encodeCoord(&xs, p.X-px, flagXShort, flagXSameOrP)
		fl |= encodeCoord(&ys, p.Y-py, flagYShort, flagYSameOrP)
		flags[i] = fl
		px, py = p.X, p.Y
	}
	// 同じフラグが続くところは繰り返しの数でまとめる
	for i := 0; i < len(flags); {
		j := i + 1
		for j < len(flags) && flags[j] == flags[i] && j-i <= 255 {
			j++
		}
		if j-i > 1 {
			w.u8(flags[i] | flagRepeat)
			w.u8(byte(j - i - 1))
		} else {
			w.u8(flags[i])
		}
		i = j
	}
	w.b = append(w.b, xs.b...)
	w.b = append(w.b, ys.b...)
	return w.b
}

// encodeCoord は前の点からの差を書き、そのフラグを返す
func encodeCoord(w *writer, d int, short, sameOrPositive byte) byte {
	switch {
	case d == 0:
		return sameOrPositive
	case d > 0 && d < 256:
		w.u8(byte(d))
		return short | sameOrPositive
	case d < 0 && d > -256:
		w.u8(byte(-d))
		return short
	default:
		w.u16(uint16(int16(d)))
		return 0
	}
}

// components は複合グリフが使うグリフの番号
func (g *Glyph) components() ([]uint16, error) {
	var ids []uint16
	err := g.eachComponent(func(idOffset int) {
		ids = append(ids, binary.BigEndian.Uint16(g.Composite[idOffset:]))
	})
	return ids, err
}

// eachComponent は複合グリフの各部品について、グリフの番号の位置（Composite の中）を渡す
func (g *Glyph) eachComponent(f func(idOffset int)) error {
	b := g.Composite
	off := 0
	for {
		if off+4 > len(b) {
			return errors.New("sfnt: truncated composite glyph")
		}
		flags := binary.BigEndian.Uint16(b[off:])
		f(off + 2)
		off += 4
		if flags&compArgsAreWords != 0 {
			off += 4
		} else {
			off += 2
		}
		switch {
		case flags&compHave2x2 != 0:
			off += 8
		case flags&compHaveXYScale != 0:
			off += 4
		case flags&compHaveScale != 0:
			off += 2
		}
		if flags&compMoreComponents == 0 {
			return nil
		}
	}
}

// SetGlyphs は glyf と loca を書き直し、外接矩形に関わる head・hhea・hmtx・maxp の値も合わせる。
// advances は各グリフの文字送り（nil なら今の値のまま）。グリフの数を変えるときは必ず渡す
func (f *Font) SetGlyphs(glyphs []Glyph, advances []int) error {
	if advances == nil {
		advances = f.Advances()
	}
	if len(advances) != len(glyphs) {
		return errors.New("sfnt: advances and glyphs differ in length")
	}
	if len(glyphs) > math.MaxUint16 {
		return errors.New("sfnt: too many glyphs")
	}
	var glyf []byte
	loca := make([]byte, 4*(len(glyphs)+1))
	hmtx := make([]byte, 4*len(glyphs))
	head := append([]byte(nil), f.Tables["head"]...)
	hhea := append([]byte(nil), f.Tables["hhea"]...)
	maxp := append([]byte(nil), f.Tables["maxp"]...)

	fontBounds := [4]int{math.MaxInt, math.MaxInt, math.MinInt, math.MinInt}
	minLSB, minRSB, maxExtent, maxAdvance := math.MaxInt, math.MaxInt, math.MinInt, 0
	maxPoints, maxContours := 0, 0
	for i, g := range glyphs {
		binary.BigEndian.PutUint32(loca[4*i:], uint32(len(glyf)))
		data := g.encode()
		glyf = append(glyf, data...)
		// glyf の各グリフは 4 バイト境界にそろえる
		for len(glyf)%4 != 0 {
			glyf = append(glyf, 0)
		}
		adv := advances[i]
		maxAdvance = max(maxAdvance, adv)
		lsb := 0
		if b, ok := g.bounds(); ok {
			lsb = int(b[0])
			fontBounds[0] = min(fontBounds[0], int(b[0]))
			fontBounds[1] = min(fontBounds[1], int(b[1]))
			fontBounds[2] = max(fontBounds[2], int(b[2]))
			fontBounds[3] = max(fontBounds[3], int(b[3]))
			minLSB = min(minLSB, int(b[0]))
			minRSB = min(minRSB, adv-int(b[2]))
			maxExtent = max(maxExtent, int(b[2]))
		}
		binary.BigEndian.PutUint16(hmtx[4*i:], uint16(adv))
		binary.BigEndian.PutUint16(hmtx[4*i+2:], uint16(int16(lsb)))
		if !g.IsComposite() {
			points := 0
			for _, c := range g.Contours {
				points += len(c)
			}
			maxPoints = max(maxPoints, points)
			maxContours = max(maxContours, len(g.Contours))
		}
	}
	binary.BigEndian.PutUint32(loca[4*len(glyphs):], uint32(len(glyf)))
	if fontBounds[0] > fontBounds[2] {
		fontBounds = [4]int{}
		minLSB, minRSB, maxExtent = 0, 0, 0
	}

	for i, v := range fontBounds {
		binary.BigEndian.PutUint16(head[36+2*i:], uint16(int16(v)))
	}
	binary.BigEndian.PutUint16(head[50:], 1) // loca は 4 バイトずつ
	binary.BigEndian.PutUint16(hhea[10:], uint16(maxAdvance))
	binary.BigEndian.PutUint16(hhea[12:], uint16(int16(minLSB)))
	binary.BigEndian.PutUint16(hhea[14:], uint16(int16(minRSB)))
	binary.BigEndian.PutUint16(hhea[16:], uint16(int16(maxExtent)))
	binary.BigEndian.PutUint16(hhea[34:], uint16(len(glyphs)))
	binary.BigEndian.PutUint16(maxp[4:], uint16(len(glyphs)))
	if len(maxp) >= 32 {
		binary.BigEndian.PutUint16(maxp[6:], uint16(maxPoints))
		binary.BigEndian.PutUint16(maxp[8:], uint16(maxContours))
	}

	f.Tables["glyf"] = glyf
	f.Tables["loca"] = loca
	f.Tables["hmtx"] = hmtx
	f.Tables["head"] = head
	f.Tables["hhea"] = hhea
	f.Tables["maxp"] = maxp
	return nil
}

type reader struct {
	b   []byte
	off int
	err error
}

func (r *reader) bytes(n int) []byte {
	if r.err != nil || n < 0 || r.off+n > len(r.b) {
		r.err = errors.New("truncated")
		return nil
	}
	v := r.b[r.off : r.off+n]
	r.off += n
	return v
}

func (r *reader) u8() byte {
	if b := r.bytes(1); b != nil {
		return b[0]
	}
	return 0
}

func (r *reader) u16() uint16 {
	if b := r.bytes(2); b != nil {
		return binary.BigEndian.Uint16(b)
	}
	return 0
}

func (r *reader) u32() uint32 {
	if b := r.bytes(4); b != nil {
		return binary.BigEndian.Uint32(b)
	}
	return 0
}

type writer struct{ b []byte }

func (w *writer) u8(v byte)    { w.b = append(w.b, v) }
func (w *writer) u16(v uint16) { w.b = binary.BigEndian.AppendUint16(w.b, v) }
func (w *writer) u32(v uint32) { w.b = binary.BigEndian.AppendUint32(w.b, v) }
