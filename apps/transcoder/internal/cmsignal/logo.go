package cmsignal

import (
	"math"
	"slices"
)

// 局ロゴの有無。画面の上の左右の隅を 1 秒ごとに切り出し、録画の中でずっと同じ場所にある輪郭をロゴとみなして、
// コマごとにそのロゴの輪郭と合う度合いを出す。CM や番宣の間はロゴが消える。
//
// 実際の録画で確かめたこと:
//   - ロゴは半透明のことが多く、1 コマの輪郭を閾値で切るだけでは見つからない
//   - 隅の平均の画像では、長く出ている静止したテロップ（通販の電話番号など）までロゴに混ざる
//   - 画素ごとの輪郭の中央値（録画の半分以上の時間に出ているもの）を使うと、ロゴだけが残る

const (
	// 切り出す画像の大きさ。640x360 に縮めた画面の上の 90 行から、左右 160 列ずつ
	logoFrameWidth  = 640
	logoFrameHeight = 90
	LogoCornerW     = 160
	LogoCornerH     = 90
	// ロゴの型を作るのに使うコマの数の上限（多いと中央値を取るのに時間がかかる）
	logoSample = 900
	// ロゴの型の輪郭とみなす強さ（上位 0.5% の強さに対する割合と、下限）
	logoMaskRatio = 0.4
	logoMaskMin   = 4.0
	// ロゴの型の画素がこれより少なければ、ロゴがないとみなす
	logoMinPixels = 15
	// ロゴのある隅では、相関の上位と下位がこれ以上離れる
	logoMinSeparation = 0.3
	// ロゴが出ているとみなす相関（上位 25% の相関に対する割合）
	logoPresentRatio = 0.5
)

// LogoFrameArgs は、1 秒ごとの画面の上の 90 行（640x360 に縮めたグレー）を標準出力に書く ffmpeg の出力の引数
func LogoFrameArgs() []string {
	return []string{
		"-map", "0:v:0", "-an", "-sn", "-dn",
		"-vf", "fps=1,scale=640:360,format=gray,crop=640:90:0:0",
		"-f", "rawvideo", "pipe:1",
	}
}

// corners は 1 コマの左右の隅（[左, 右]、それぞれ LogoCornerH 行 x LogoCornerW 列）
type corners [2][]uint8

// cutCorners は LogoFrameArgs の 1 コマから左右の隅を切り出す
func cutCorners(frame []byte) corners {
	var c corners
	for side := range 2 {
		c[side] = make([]uint8, LogoCornerW*LogoCornerH)
		x0 := 0
		if side == 1 {
			x0 = logoFrameWidth - LogoCornerW
		}
		for y := range LogoCornerH {
			copy(c[side][y*LogoCornerW:(y+1)*LogoCornerW], frame[y*logoFrameWidth+x0:y*logoFrameWidth+x0+LogoCornerW])
		}
	}
	return c
}

// gx・gy は画像の p 画素の横と縦の輪郭（両隣の差）。端の画素では呼ばない
func gx(img []uint8, p int) float32 { return float32(img[p+1]) - float32(img[p-1]) }
func gy(img []uint8, p int) float32 {
	return float32(img[p+LogoCornerW]) - float32(img[p-LogoCornerW])
}

// LogoScores はコマごとの、ロゴの輪郭と合う度合い（-1〜1）。ロゴが見つからなければ nil。
// 左右の隅のうち、相関がはっきり 2 つに分かれる（出たり消えたりする）もので、出ている時間が長い方を使う。
// 局や番組のロゴは CM の間のほかはずっと出ているが、ワイプや株価の表示などは番組の一部でしか出ない
func LogoScores(frames []corners) []float32 {
	m, scores := buildLogoModel(frames)
	if m == nil {
		return nil
	}
	return scores
}

// LogoModel はロゴの型（どちらの隅か、画素ごとの輪郭、輪郭の強い画素）
type LogoModel struct {
	side   int
	tx, ty []float32
	mask   []int
}

// NewLogoModel は frames からロゴの型を作る（LogoScores と同じ作り方）。ロゴが見つからなければ nil
func NewLogoModel(frames []corners) *LogoModel {
	m, _ := buildLogoModel(frames)
	return m
}

// Scores はコマごとの、ロゴの輪郭と合う度合い（-1〜1）
func (m *LogoModel) Scores(frames []corners) []float32 {
	out := make([]float32, len(frames))
	for i, f := range frames {
		out[i] = correlate(f[m.side], m.tx, m.ty, m.mask)
	}
	return out
}

// buildLogoModel はロゴの型と、frames のコマごとの度合い
func buildLogoModel(frames []corners) (*LogoModel, []float32) {
	var best *LogoModel
	var bestScores []float32
	bestPresent := 0.0
	for side := range 2 {
		imgs := make([][]uint8, len(frames))
		for i, f := range frames {
			imgs[i] = f[side]
		}
		m, scores := sideScores(imgs)
		if scores == nil {
			continue
		}
		sorted := slices.Clone(scores)
		slices.Sort(sorted)
		if float64(percentile(sorted, 75)-percentile(sorted, 10)) < logoMinSeparation {
			continue
		}
		present := float64(len(sorted)-countBelow(sorted, percentile(sorted, 75)*logoPresentRatio)) / float64(len(sorted))
		if present > bestPresent {
			m.side = side
			best, bestScores, bestPresent = m, scores, present
		}
	}
	return best, bestScores
}

// countBelow は並べ替えた v のうち、t 以下の数
func countBelow(sorted []float32, t float32) int {
	n, _ := slices.BinarySearchFunc(sorted, t, func(a, b float32) int {
		if a <= b {
			return -1
		}
		return 1
	})
	return n
}

// sideScores は 1 つの隅のロゴの型を作り、その型とコマごとの相関を返す。型が作れなければ nil。
// 1 回目は全体から型を作り、2 回目は相関の高い（ロゴがありそうな）コマだけから作り直す
func sideScores(imgs [][]uint8) (*LogoModel, []float32) {
	if len(imgs) == 0 {
		return nil, nil
	}
	use := make([]bool, len(imgs))
	for i := range use {
		use[i] = true
	}
	var scores []float32
	var m *LogoModel
	for range 2 {
		tx, ty, mask := template(imgs, use)
		if len(mask) < logoMinPixels {
			return nil, nil
		}
		m = &LogoModel{tx: tx, ty: ty, mask: mask}
		scores = make([]float32, len(imgs))
		for i, img := range imgs {
			scores[i] = correlate(img, tx, ty, mask)
		}
		sorted := slices.Clone(scores)
		slices.Sort(sorted)
		cut := percentile(sorted, 40)
		for i, s := range scores {
			use[i] = s >= cut
		}
	}
	return m, scores
}

// template は use のコマの、画素ごとの輪郭の中央値（ロゴの型）と、輪郭の強い画素
func template(imgs [][]uint8, use []bool) (tx, ty []float32, mask []int) {
	var picked []int
	for i, u := range use {
		if u {
			picked = append(picked, i)
		}
	}
	// 多ければ間引く（中央値は少しのコマでも変わらない）
	if len(picked) > logoSample {
		step := float64(len(picked)) / logoSample
		thin := make([]int, 0, logoSample)
		for k := range logoSample {
			thin = append(thin, picked[int(float64(k)*step)])
		}
		picked = thin
	}
	n := LogoCornerW * LogoCornerH
	tx, ty = make([]float32, n), make([]float32, n)
	mag := make([]float32, n)
	buf := make([]float32, len(picked))
	for y := 2; y < LogoCornerH-2; y++ {
		for x := 2; x < LogoCornerW-2; x++ {
			p := y*LogoCornerW + x
			for k, i := range picked {
				buf[k] = gx(imgs[i], p)
			}
			tx[p] = median(buf)
			for k, i := range picked {
				buf[k] = gy(imgs[i], p)
			}
			ty[p] = median(buf)
			mag[p] = float32(math.Hypot(float64(tx[p]), float64(ty[p])))
		}
	}
	sorted := slices.Clone(mag)
	slices.Sort(sorted)
	thr := max(logoMaskMin, float64(percentile(sorted, 99.5))*logoMaskRatio)
	for p, m := range mag {
		if float64(m) > thr {
			mask = append(mask, p)
		}
	}
	return tx, ty, mask
}

// correlate はコマの輪郭とロゴの型の輪郭の、mask の画素での相関（-1〜1）
func correlate(img []uint8, tx, ty []float32, mask []int) float32 {
	var dot, fn, tn float64
	for _, p := range mask {
		fx, fy := gx(img, p), gy(img, p)
		dot += float64(fx*tx[p] + fy*ty[p])
		fn += float64(fx*fx + fy*fy)
		tn += float64(tx[p]*tx[p] + ty[p]*ty[p])
	}
	return float32(dot / (math.Sqrt(fn)*math.Sqrt(tn) + 1e-6))
}

// median は v の中央値（v は並べ替える）
func median(v []float32) float32 {
	slices.Sort(v)
	return v[len(v)/2]
}

// percentile は並べ替えた v の p パーセンタイル
func percentile(sorted []float32, p float64) float32 {
	if len(sorted) == 0 {
		return 0
	}
	i := int(math.Round(p / 100 * float64(len(sorted)-1)))
	return sorted[i]
}
