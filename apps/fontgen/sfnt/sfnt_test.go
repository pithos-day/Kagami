package sfnt

import (
	"bytes"
	"encoding/binary"
	"reflect"
	"testing"
)

// square は (x0, y0)-(x1, y1) の時計回りの四角
func square(x0, y0, x1, y1 int) []Point {
	return []Point{{x0, y0, true}, {x0, y1, true}, {x1, y1, true}, {x1, y0, true}}
}

// testFont は小さなフォントを作る。
// glyph 0: .notdef、1: 'A'（四角）、2: 'B'（曲線と穴）、3: 空白、4: 'C'（glyph 1 と 2 の複合）
func testFont(t *testing.T) *Font {
	t.Helper()
	head := make([]byte, 54)
	binary.BigEndian.PutUint32(head, 0x00010000)
	binary.BigEndian.PutUint32(head[12:], 0x5F0F3CF5)
	binary.BigEndian.PutUint16(head[18:], 1000)
	hhea := make([]byte, 36)
	binary.BigEndian.PutUint32(hhea, 0x00010000)
	maxp := make([]byte, 32)
	binary.BigEndian.PutUint32(maxp, 0x00010000)
	post := make([]byte, 32)
	binary.BigEndian.PutUint32(post, 0x00020000)
	os2 := make([]byte, 96)
	f := &Font{Tables: map[string][]byte{
		"head": head, "hhea": hhea, "maxp": maxp, "post": post, "OS/2": os2,
		"name": []byte("name"), "GSUB": []byte("gsub"), "DSIG": []byte("dsig"),
	}}

	var comp writer
	comp.u16(compArgsAreWords | compMoreComponents)
	comp.u16(1)
	comp.u16(0)
	comp.u16(0)
	comp.u16(0) // 引数は byte
	comp.u16(2)
	comp.u8(10)
	comp.u8(0)
	glyphs := []Glyph{
		{Contours: [][]Point{square(50, 0, 450, 700)}},
		{Contours: [][]Point{square(0, 0, 500, 700)}, Instructions: []byte{0xB0, 0x01}},
		{Contours: [][]Point{
			{{0, 0, true}, {0, 700, true}, {300, 700, false}, {500, 350, true}, {300, 0, false}},
			{{100, 100, true}, {300, 100, true}, {300, 600, true}, {100, 600, true}},
		}},
		{},
		{Composite: comp.b, compositeBounds: [4]int16{0, 0, 510, 700}},
	}
	if err := f.SetGlyphs(glyphs, []int{1000, 1000, 500, 1000, 1000}); err != nil {
		t.Fatal(err)
	}
	f.Tables["cmap"] = encodeCmap(map[rune]uint16{'A': 1, 'B': 2, ' ': 3, 'C': 4, 0x20000: 1})
	parsed, err := Parse(f.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func TestRoundTrip(t *testing.T) {
	f := testFont(t)
	glyphs, err := f.Glyphs()
	if err != nil {
		t.Fatal(err)
	}
	if len(glyphs) != 5 {
		t.Fatalf("glyphs = %d", len(glyphs))
	}
	if !reflect.DeepEqual(glyphs[1].Contours, [][]Point{square(0, 0, 500, 700)}) {
		t.Errorf("glyph 1 = %v", glyphs[1].Contours)
	}
	if !bytes.Equal(glyphs[1].Instructions, []byte{0xB0, 0x01}) {
		t.Errorf("instructions = %v", glyphs[1].Instructions)
	}
	if len(glyphs[2].Contours) != 2 || glyphs[2].Contours[0][2].OnCurve {
		t.Errorf("glyph 2 = %v", glyphs[2].Contours)
	}
	if glyphs[3].Contours != nil || glyphs[3].IsComposite() {
		t.Errorf("glyph 3 should be empty")
	}
	ids, err := glyphs[4].components()
	if err != nil || !reflect.DeepEqual(ids, []uint16{1, 2}) {
		t.Errorf("components = %v, %v", ids, err)
	}
	if got := f.Advances(); !reflect.DeepEqual(got, []int{1000, 1000, 500, 1000, 1000}) {
		t.Errorf("advances = %v", got)
	}
	m, err := f.CharMap()
	if err != nil {
		t.Fatal(err)
	}
	if want := map[rune]uint16{'A': 1, 'B': 2, ' ': 3, 'C': 4, 0x20000: 1}; !reflect.DeepEqual(m, want) {
		t.Errorf("cmap = %v", m)
	}
	// head の外接矩形と hmtx の lsb
	head := f.Tables["head"]
	if xMax := int16(binary.BigEndian.Uint16(head[40:])); xMax != 510 {
		t.Errorf("head xMax = %d", xMax)
	}
	if lsb := int16(binary.BigEndian.Uint16(f.Tables["hmtx"][4*0+2:])); lsb != 50 {
		t.Errorf("lsb = %d", lsb)
	}
}

func TestChecksumAdjustment(t *testing.T) {
	b := testFont(t).Bytes()
	if got := checksum(b); got != checksumMagic {
		t.Errorf("whole font checksum = %#x, want %#x", got, uint32(checksumMagic))
	}
}

func TestSubset(t *testing.T) {
	s, err := NewSubsetter(testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Covered([]rune{'C', 'Z'}); !reflect.DeepEqual(got, []rune{'C'}) {
		t.Errorf("covered = %q", got)
	}
	sub, err := s.Subset([]rune{'C', 'Z'})
	if err != nil {
		t.Fatal(err)
	}
	sub, err = Parse(sub.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for _, tag := range []string{"GSUB", "DSIG"} {
		if _, ok := sub.Tables[tag]; ok {
			t.Errorf("%s should be dropped", tag)
		}
	}
	// .notdef、C、C の部品（A と B）の 4 つ
	if sub.NumGlyphs() != 4 {
		t.Fatalf("glyphs = %d", sub.NumGlyphs())
	}
	m, err := sub.CharMap()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(m, map[rune]uint16{'C': 1}) {
		t.Errorf("cmap = %v", m)
	}
	glyphs, err := sub.Glyphs()
	if err != nil {
		t.Fatal(err)
	}
	ids, _ := glyphs[1].components()
	if !reflect.DeepEqual(ids, []uint16{2, 3}) {
		t.Errorf("remapped components = %v", ids)
	}
	if !reflect.DeepEqual(glyphs[3].Contours, testGlyphs(t)[2].Contours) {
		t.Errorf("component glyph changed")
	}
	if got := sub.Advances(); !reflect.DeepEqual(got, []int{1000, 1000, 1000, 500}) {
		t.Errorf("advances = %v", got)
	}
	if v := binary.BigEndian.Uint32(sub.Tables["post"]); v != 0x00030000 {
		t.Errorf("post version = %#x", v)
	}
	os2 := sub.Tables["OS/2"]
	if first, last := binary.BigEndian.Uint16(os2[64:]), binary.BigEndian.Uint16(os2[66:]); first != 'C' || last != 'C' {
		t.Errorf("OS/2 char index = %c..%c", first, last)
	}
}

func testGlyphs(t *testing.T) []Glyph {
	g, err := testFont(t).Glyphs()
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestWOFF2(t *testing.T) {
	f := testFont(t)
	w, err := f.WOFF2()
	if err != nil {
		t.Fatal(err)
	}
	if string(w[:4]) != "wOF2" || len(w)%4 != 0 {
		t.Fatalf("bad header or padding")
	}
	if got := binary.BigEndian.Uint32(w[8:]); int(got) != len(w) {
		t.Errorf("length = %d, want %d", got, len(w))
	}
	if got := binary.BigEndian.Uint32(w[16:]); int(got) != len(f.Bytes()) {
		t.Errorf("totalSfntSize = %d, want %d", got, len(f.Bytes()))
	}
	tables, err := readWOFF2(w)
	if err != nil {
		t.Fatal(err)
	}
	orig, _ := Parse(f.Bytes())
	for tag, data := range orig.Tables {
		if !bytes.Equal(tables[tag], data) {
			t.Errorf("table %q differs", tag)
		}
	}
}

func TestBase128(t *testing.T) {
	for v, want := range map[uint32][]byte{0: {0}, 127: {0x7F}, 128: {0x81, 0}, 63 << 14: {0xBF, 0x80, 0}} {
		if got := appendBase128(nil, v); !bytes.Equal(got, want) {
			t.Errorf("%d: %x, want %x", v, got, want)
		}
	}
}
