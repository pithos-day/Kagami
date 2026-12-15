// Package cmvprint は CM の映像の指紋。
//
// 音の指紋（cmprint）は一致とみなすまでに 1 秒ほどの音が要るが、映像なら 1 コマで CM と、CM の中の位置まで分かる。
// コマを 32x32 のグレーに縮め、DCT の低い周波数（16x16）の係数が中央値より大きいかを 256 ビットにする（pHash）。
// 縮めて低い周波数だけを見るので、画質の違いや再エンコードに強い。真っ黒・真っ白など絵柄のないコマは、
// どの CM にも出てくるので指紋にしない。
package cmvprint

import (
	"math"
	"math/bits"
	"slices"
)

const (
	// Size はコマを縮める大きさ（Size x Size のグレー）
	Size = 32
	// FrameBytes は 1 コマの大きさ
	FrameBytes = Size * Size
	// Version は指紋の作り方の版。変えたら、集めた CM の指紋は作り直す
	Version = 1
	// LiveFPS はライブのコマを指紋にする間隔（1 秒あたり）
	LiveFPS = 10

	coef = 16
	// 画素の標準偏差がこれより小さいコマ（絵柄のないコマ）は指紋にしない
	minStdDev = 12.0
)

// Hash は 1 コマの指紋（256 ビット）
type Hash [4]uint64

// Distance は 2 つの指紋の違うビットの数（0〜256）
func Distance(a, b Hash) int {
	return bits.OnesCount64(a[0]^b[0]) + bits.OnesCount64(a[1]^b[1]) +
		bits.OnesCount64(a[2]^b[2]) + bits.OnesCount64(a[3]^b[3])
}

// dctCos[u][x] は 1 次元の DCT の係数
var dctCos = func() [coef][Size]float64 {
	var c [coef][Size]float64
	for u := range coef {
		for x := range Size {
			c[u][x] = math.Cos(float64(2*x+1) * float64(u) * math.Pi / (2 * Size))
		}
	}
	return c
}()

// FromGray は Size x Size のグレーのコマ（FrameBytes バイト）の指紋。絵柄のないコマなら false
func FromGray(img []byte) (Hash, bool) {
	if len(img) < FrameBytes {
		return Hash{}, false
	}
	var sum, sq float64
	for _, v := range img[:FrameBytes] {
		f := float64(v)
		sum += f
		sq += f * f
	}
	mean := sum / FrameBytes
	if math.Sqrt(max(sq/FrameBytes-mean*mean, 0)) < minStdDev {
		return Hash{}, false
	}
	// 行ごとに横の DCT（低い coef 個だけ）、それから縦の DCT
	var rows [Size][coef]float64
	for y := range Size {
		line := img[y*Size : (y+1)*Size]
		for u := range coef {
			var s float64
			for x, v := range line {
				s += float64(v) * dctCos[u][x]
			}
			rows[y][u] = s
		}
	}
	var c [coef * coef]float64
	for v := range coef {
		for u := range coef {
			var s float64
			for y := range Size {
				s += rows[y][u] * dctCos[v][y]
			}
			c[v*coef+u] = s
		}
	}
	// 直流（明るさの平均）は除いて中央値を取る。直流のビットはいつも 0
	ac := slices.Clone(c[1:])
	slices.Sort(ac)
	med := (ac[len(ac)/2-1] + ac[len(ac)/2]) / 2
	var h Hash
	for i := 1; i < len(c); i++ {
		if c[i] > med {
			h[i/64] |= 1 << (i % 64)
		}
	}
	return h, true
}
