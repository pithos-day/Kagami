package embolden

import (
	"math"
	"testing"
)

// square は (x0, y0)-(x1, y1) の四角。cw なら時計回り（TrueType の外側の輪郭の向き）
func square(x0, y0, x1, y1 float64, cw bool) Contour {
	c := Contour{{x0, y0, true}, {x0, y1, true}, {x1, y1, true}, {x1, y0, true}}
	if !cw {
		c[1], c[3] = c[3], c[1]
	}
	return c
}

func bounds(c Contour) (x0, y0, x1, y1 float64) {
	x0, y0, x1, y1 = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range c {
		x0, y0 = math.Min(x0, p.X), math.Min(y0, p.Y)
		x1, y1 = math.Max(x1, p.X), math.Max(y1, p.Y)
	}
	return
}

func near(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

func TestOuterContourGrowsByHalfOnEachSide(t *testing.T) {
	for _, cw := range []bool{true, false} {
		got := Embolden([]Contour{square(0, 0, 100, 100, cw)}, 20, 10)
		x0, y0, x1, y1 := bounds(got[0])
		near(t, "xMin", x0, -10)
		near(t, "xMax", x1, 110)
		near(t, "yMin", y0, -5)
		near(t, "yMax", y1, 105)
	}
}

func TestHoleShrinks(t *testing.T) {
	// 外側は時計回り、穴は反時計回り（TrueType の規約）
	outer := square(0, 0, 100, 100, true)
	hole := square(30, 30, 70, 70, false)
	got := Embolden([]Contour{outer, hole}, 10, 10)
	x0, y0, x1, y1 := bounds(got[1])
	near(t, "hole xMin", x0, 35)
	near(t, "hole yMin", y0, 35)
	near(t, "hole xMax", x1, 65)
	near(t, "hole yMax", y1, 65)
}

func TestKeepsInputAndOnCurveFlags(t *testing.T) {
	in := Contour{{0, 0, true}, {0, 100, false}, {100, 100, true}, {100, 0, true}}
	got := Embolden([]Contour{in}, 10, 10)
	if in[0].X != 0 || in[0].Y != 0 {
		t.Fatal("input was modified")
	}
	for i := range in {
		if got[0][i].OnCurve != in[i].OnCurve {
			t.Errorf("point %d: OnCurve changed", i)
		}
	}
}

func TestSharpCornerIsLimited(t *testing.T) {
	// 細い三角形の鋭い先端は、幅の miterLimit 倍より遠くへ飛ばない
	tri := Contour{{0, 0, true}, {50, 1000, true}, {100, 0, true}}
	got := Embolden([]Contour{tri}, 20, 20)
	dy := got[0][1].Y - tri[1].Y
	if dy <= 0 || dy > miterLimit*10+1e-9 {
		t.Errorf("tip moved by %v", dy)
	}
}

func TestDuplicatePointsDoNotBreak(t *testing.T) {
	c := Contour{{0, 0, true}, {0, 0, true}, {0, 100, true}, {100, 100, true}, {100, 0, true}}
	got := Embolden([]Contour{c}, 10, 10)
	for _, p := range got[0] {
		if math.IsNaN(p.X) || math.IsNaN(p.Y) {
			t.Fatal("NaN")
		}
	}
	near(t, "x", got[0][0].X, -5)
	near(t, "y", got[0][0].Y, -5)
}
