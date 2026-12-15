// Package embolden は、フォントの輪郭を外側へ広げて太らせる。
//
// 輪郭は点の列（曲線上の点かどうかの印つき）として受け取り、フォントの形式には触れない。
// TrueType の 2 次ベジェでも CFF の 3 次ベジェでも、制御点を含めた多角形として同じように扱える。
// このパッケージは Kagami に依存しない（将来は別のライブラリに分ける）。
//
// 考え方: 各辺を外向きの法線の方向へ、太らせる幅の半分だけ平行に動かし、
// 隣り合う辺を動かした直線の交点を新しい頂点にする。
// 外側の輪郭は外へ、内側の穴は内へ広がるので、線がどこでも同じ幅だけ太る。
package embolden

import "math"

// Point は輪郭の点。OnCurve が false の点は曲線の制御点。
type Point struct {
	X, Y    float64
	OnCurve bool
}

// Contour は閉じた輪郭。最後の点から最初の点へもつながっている。
type Contour []Point

// miterLimit は、角を尖らせる長さの上限（広げる幅に対する倍率）。
// 鋭い角ほど交点が遠くへ飛ぶので、ここで止める
const miterLimit = 2.0

// 法線の和がこれより短い（ほぼ真後ろへ折り返す）点は動かさない。動かす向きが定まらないため
const minBisector = 1e-6

// Embolden は輪郭を太らせた新しい輪郭を返す（受け取った輪郭は変えない）。
// width と height は太らせる幅の合計で、左右（上下）にその半分ずつ広がる。
// 輪郭の向き（時計回りか反時計回りか）は全体の符号付き面積から決めるので、どちらの規約のフォントでも使える
func Embolden(contours []Contour, width, height float64) []Contour {
	out := make([]Contour, len(contours))
	sign := orientation(contours)
	for i, c := range contours {
		out[i] = emboldenContour(c, width/2, height/2, sign)
	}
	return out
}

// orientation は、外側の輪郭が時計回り（y が上向きの座標で面積が負）なら 1、反時計回りなら -1 を返す。
// 面積が 0（点がない、線だけなど）なら TrueType の規約に合わせて 1
func orientation(contours []Contour) float64 {
	area := 0.0
	for _, c := range contours {
		for i := range c {
			p, q := c[i], c[(i+1)%len(c)]
			area += p.X*q.Y - q.X*p.Y
		}
	}
	if area > 0 {
		return -1
	}
	return 1
}

type vec struct{ x, y float64 }

func (a vec) add(b vec) vec       { return vec{a.x + b.x, a.y + b.y} }
func (a vec) dot(b vec) float64   { return a.x*b.x + a.y*b.y }
func (a vec) scale(s float64) vec { return vec{a.x * s, a.y * s} }
func (a vec) length() float64     { return math.Hypot(a.x, a.y) }

// unit は p から q への単位ベクトル。同じ点なら ok は false
func unit(p, q Point) (vec, bool) {
	d := vec{q.X - p.X, q.Y - p.Y}
	l := d.length()
	if l == 0 {
		return vec{}, false
	}
	return d.scale(1 / l), true
}

// emboldenContour は 1 つの輪郭の各点を、前後の辺を外へ動かした直線の交点へ動かす。
// sign は外向きの法線の向き（orientation の値）
func emboldenContour(c Contour, hx, hy, sign float64) Contour {
	n := len(c)
	out := make(Contour, n)
	copy(out, c)
	if n < 2 {
		return out
	}
	// 辺の向き d に対する外向きの法線。時計回りなら (-d.y, d.x)
	normal := func(d vec) vec { return vec{-d.y * sign, d.x * sign} }
	for i := range c {
		// 同じ位置に重なった点は飛ばして、前後の別の点を探す
		in, okIn := vec{}, false
		for k := 1; k < n && !okIn; k++ {
			in, okIn = unit(c[(i-k+n)%n], c[i])
		}
		out2, okOut := vec{}, false
		for k := 1; k < n && !okOut; k++ {
			out2, okOut = unit(c[i], c[(i+k)%n])
		}
		if !okIn || !okOut {
			continue
		}
		n1, n2 := normal(in), normal(out2)
		// 2 本の辺をそれぞれ法線の方向へ 1 動かした直線の交点は、(n1 + n2) / (1 + n1・n2) だけずれた位置。
		// 鋭い角では遠くへ飛ぶので、同じ向きのまま miterLimit で止める
		bisector := n1.add(n2)
		bl := bisector.length()
		if bl < minBisector {
			continue
		}
		dist := bl / (1 + n1.dot(n2))
		shift := bisector.scale(math.Min(dist, miterLimit) / bl)
		out[i].X += shift.x * hx
		out[i].Y += shift.y * hy
	}
	return out
}
