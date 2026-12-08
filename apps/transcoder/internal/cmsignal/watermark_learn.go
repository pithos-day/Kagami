package cmsignal

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

// 局のウォーターマークの型を、同じ局の違う番組の録画から作る（watermarks.json に登録していない局のため）。
//
// ウォーターマークは、どの番組でも右上の同じ場所に同じ形で出ている。番組ロゴやテロップは番組ごとに違うので、
// 違う番組の録画のどれにも出ている輪郭を残すと、ウォーターマークだけが残る。
//
// 実際の録画（北海道の 5 局と NHK）で確かめたこと:
//   - 録画ごとに「ずっとある輪郭」を出してから合わせると、番組の大きなタイトルなどに引っ張られる。
//     録画ごとに同じ数のコマを取って混ぜ、輪郭の中央値を取ると、1 本の番組だけにある輪郭は残らない
//   - 同じ局のニュースのテロップの帯は、番組が違っても同じ場所に出るので残る。帯の枠は長い直線なので除き、
//     残った輪郭が一番多く集まる窓（ウォーターマークの大きさ）を選ぶ
//   - はっきり映る録画にだけ出る細かい輪郭まで入れると、背景の明るい番組で点数が下がる。
//     どの録画でも合う輪郭だけを点にする
//   - 同じ局の自社制作の番組（ニュース・情報番組）だけだと、自社のテロップまで型に入る。映画やアニメなど、
//     作りの違う番組が混ざるほどよい
//   - NHK のように CM のない局は、何かがずっと出ていても、出たり消えたりしないので型にしない

const (
	// LearnFrames は、型を作るのに録画 1 本から使うコマの数（100 では NHK を型にしてしまった）
	LearnFrames = 300
	// どの録画でも、輪郭がこの割合以上のコマに出ていれば、ウォーターマークの候補にする
	learnPresentFrac = 0.25
	// 候補にする輪郭の強さ
	learnEdgeMin = 1.5
	// これ以上続く横か縦の線は、テロップの帯の枠とみなして除く
	learnLineMin = 40
	// ウォーターマークを探す窓の大きさ（右上の隅の 160x90 の中）
	learnWindowW = 48
	learnWindowH = 32
	// 窓の中の候補がこれより少なければ、型にしない
	learnWindowMin = 10
	// 型の点がこれより少なければ、型にしない
	learnPointsMin = 60
	// 型の点にするのは、合うコマの中でこの割合以上合う輪郭
	learnPointAgree = 0.5
	// 出たり消えたりするかの確かめ。どれかの録画で、ウォーターマークの度合いが WATERMARK_ON 以上のコマが
	// learnOnMin 以上あり、どれかの録画で WATERMARK_OFF 以下のコマ（CM）が learnOffMin 以上あること
	learnOn     = 0.4
	learnOff    = 0.1
	learnOnMin  = 0.5
	learnOffMin = 0.06
)

var (
	errLearnFewRecordings = errors.New("録画が足りない")
	errLearnNoCandidate   = errors.New("どの録画にも出ている輪郭の塊がない")
	errLearnFewFrames     = errors.New("ウォーターマークが映ったコマが少ない")
	errLearnFewPoints     = errors.New("型の点が少ない")
)

// LearnWatermark は、同じ局の録画ごとの右上の隅のコマ（録画ごとに LearnFrames ほど）から、ウォーターマークの型を作る。
// 型が作れなければ（候補がない・出たり消えたりしない）、理由のエラーを返す
func LearnWatermark(recordings [][][]uint8) (*WatermarkTemplate, error) {
	if len(recordings) < 2 {
		return nil, errLearnFewRecordings
	}
	n := LogoCornerW * LogoCornerH
	// どの録画からも同じ数のコマを取って混ぜ、画素ごとの輪郭の中央値を取る
	var pooled [][]uint8
	for _, frames := range recordings {
		pooled = append(pooled, frames...)
	}
	all := make([]int, n)
	for p := range all {
		all[p] = p
	}
	rx, ry := medianGradient(pooled, interior(all))
	// どの録画でも、その輪郭が learnPresentFrac 以上のコマに出ているところ
	common := make([]bool, n)
	for _, p := range interior(all) {
		if math.Hypot(float64(rx[p]), float64(ry[p])) <= learnEdgeMin {
			continue
		}
		common[p] = true
		for _, frames := range recordings {
			if agreeFrac(frames, p, rx[p], ry[p]) < learnPresentFrac {
				common[p] = false
				break
			}
		}
	}
	// テロップの帯の枠を除き、残った輪郭が一番多く集まる窓を選ぶ（同じ数なら右上に近い方）
	common = and(dropLines(dilate(common, 1)), common)
	wx, wy, count := densestWindow(common)
	if count < learnWindowMin {
		return nil, errLearnNoCandidate
	}
	seed := make([]bool, n)
	for y := wy; y < wy+learnWindowH; y++ {
		for x := wx; x < wx+learnWindowW; x++ {
			seed[y*LogoCornerW+x] = common[y*LogoCornerW+x]
		}
	}
	region := interiorMask(dilate(seed, 2))
	regionPts := maskPoints(region)
	// 窓のまわりで、ウォーターマークが映ったコマを選び、その輪郭の中央値を取り直す（3 回）
	mask := maskPoints(seed)
	tx, ty := rx, ry
	for range 3 {
		scores := make([][]float32, len(recordings))
		var flat []float32
		for i, frames := range recordings {
			scores[i] = make([]float32, len(frames))
			for k, f := range frames {
				scores[i][k] = agreeRatio(f, mask, tx, ty)
			}
			flat = append(flat, scores[i]...)
		}
		slices.Sort(flat)
		cut := max(learnOn, percentile(flat, 80))
		selected := make([][][]uint8, len(recordings))
		var picked [][]uint8
		for i, frames := range recordings {
			for k, f := range frames {
				if scores[i][k] >= cut {
					selected[i] = append(selected[i], f)
				}
			}
			picked = append(picked, selected[i]...)
		}
		if len(picked) < 10 {
			return nil, errLearnFewFrames
		}
		tx, ty = medianGradient(picked, regionPts)
		mask = mask[:0]
		for _, p := range regionPts {
			if math.Hypot(float64(tx[p]), float64(ty[p])) <= learnEdgeMin {
				continue
			}
			ok := true
			for _, frames := range selected {
				if len(frames) >= 5 && agreeFrac(frames, p, tx[p], ty[p]) < learnPointAgree {
					ok = false
					break
				}
			}
			if ok {
				mask = append(mask, p)
			}
		}
		if len(mask) == 0 {
			return nil, errLearnFewPoints
		}
	}
	if len(mask) < learnPointsMin {
		return nil, fmt.Errorf("%w（%d 点）", errLearnFewPoints, len(mask))
	}
	t := &WatermarkTemplate{Points: make([][4]float32, len(mask))}
	for i, p := range mask {
		t.Points[i] = [4]float32{float32(p % LogoCornerW), float32(p / LogoCornerW), round1(tx[p]), round1(ty[p])}
	}
	// CM で消えるか（ずっと出ている局の飾りや、CM のない局は型にしない）
	var on, off float64
	for _, frames := range recordings {
		scores := WatermarkScores(rightOnly(frames), t)
		var nOn, nOff int
		for _, s := range scores {
			if s >= learnOn {
				nOn++
			}
			if s <= learnOff {
				nOff++
			}
		}
		on = max(on, float64(nOn)/float64(len(scores)))
		off = max(off, float64(nOff)/float64(len(scores)))
	}
	if on < learnOnMin || off < learnOffMin {
		return nil, fmt.Errorf("出たり消えたりしない（出ている割合 %.2f、消えている割合 %.2f）", on, off)
	}
	return t, nil
}

// SampleFrames は、frames から右上の隅を最大 n コマ、等しい間隔で取る（型を作るために残す分）
func SampleFrames(frames []corners, n int) [][]uint8 {
	if len(frames) == 0 || n <= 0 {
		return nil
	}
	k := min(n, len(frames))
	out := make([][]uint8, k)
	for i := range k {
		j := 0
		if k > 1 {
			j = int(math.Round(float64(i) * float64(len(frames)-1) / float64(k-1)))
		}
		out[i] = frames[j][1]
	}
	return out
}

func rightOnly(frames [][]uint8) []corners {
	out := make([]corners, len(frames))
	for i, f := range frames {
		out[i][1] = f
	}
	return out
}

// agreesAt は、画像の p 画素の輪郭が (tx, ty) と合うか（WatermarkScores と同じ決まり）
func agreesAt(img []uint8, p int, tx, ty float32) bool {
	fx, fy := gx(img, p), gy(img, p)
	fn := float32(math.Hypot(float64(fx), float64(fy)))
	tn := float32(math.Hypot(float64(tx), float64(ty)))
	return fn > watermarkMin && fx*tx+fy*ty > watermarkCos*fn*tn
}

// agreeFrac は、frames のうち p 画素の輪郭が (tx, ty) と合うコマの割合
func agreeFrac(frames [][]uint8, p int, tx, ty float32) float64 {
	hit := 0
	for _, f := range frames {
		if agreesAt(f, p, tx, ty) {
			hit++
		}
	}
	return float64(hit) / float64(len(frames))
}

// agreeRatio は、1 コマのうち mask の画素で輪郭が合う割合
func agreeRatio(img []uint8, mask []int, tx, ty []float32) float32 {
	hit := 0
	for _, p := range mask {
		if agreesAt(img, p, tx[p], ty[p]) {
			hit++
		}
	}
	return float32(hit) / float32(len(mask))
}

// medianGradient は、points の画素ごとの、frames の輪郭の中央値
func medianGradient(frames [][]uint8, points []int) (tx, ty []float32) {
	n := LogoCornerW * LogoCornerH
	tx, ty = make([]float32, n), make([]float32, n)
	buf := make([]float32, len(frames))
	for _, p := range points {
		for k, f := range frames {
			buf[k] = gx(f, p)
		}
		tx[p] = median(buf)
		for k, f := range frames {
			buf[k] = gy(f, p)
		}
		ty[p] = median(buf)
	}
	return tx, ty
}

// interior は、points のうち隅の端から 2 画素より内側のもの（輪郭は両隣の差なので端では取れない）
func interior(points []int) []int {
	var out []int
	for _, p := range points {
		x, y := p%LogoCornerW, p/LogoCornerW
		if x >= 2 && x < LogoCornerW-2 && y >= 2 && y < LogoCornerH-2 {
			out = append(out, p)
		}
	}
	return out
}

func interiorMask(m []bool) []bool {
	out := make([]bool, len(m))
	for _, p := range interior(maskPoints(m)) {
		out[p] = true
	}
	return out
}

func maskPoints(m []bool) []int {
	var out []int
	for p, v := range m {
		if v {
			out = append(out, p)
		}
	}
	return out
}

func and(a, b []bool) []bool {
	out := make([]bool, len(a))
	for p := range a {
		out[p] = a[p] && b[p]
	}
	return out
}

// dilate は、上下左右に k 画素ずつ広げる
func dilate(m []bool, k int) []bool {
	for range k {
		d := slices.Clone(m)
		for p, v := range m {
			if !v {
				continue
			}
			x, y := p%LogoCornerW, p/LogoCornerW
			if x > 0 {
				d[p-1] = true
			}
			if x < LogoCornerW-1 {
				d[p+1] = true
			}
			if y > 0 {
				d[p-LogoCornerW] = true
			}
			if y < LogoCornerH-1 {
				d[p+LogoCornerW] = true
			}
		}
		m = d
	}
	return m
}

// dropLines は、横か縦に learnLineMin 画素以上続く線を除く
func dropLines(m []bool) []bool {
	out := slices.Clone(m)
	at := func(i, j int, horizontal bool) int {
		if horizontal {
			return i*LogoCornerW + j
		}
		return j*LogoCornerW + i
	}
	for _, horizontal := range []bool{true, false} {
		rows, cols := LogoCornerH, LogoCornerW
		if !horizontal {
			rows, cols = LogoCornerW, LogoCornerH
		}
		for i := range rows {
			for j := 0; j < cols; {
				if !m[at(i, j, horizontal)] {
					j++
					continue
				}
				k := j
				for k < cols && m[at(i, k, horizontal)] {
					k++
				}
				if k-j >= learnLineMin {
					for l := j; l < k; l++ {
						out[at(i, l, horizontal)] = false
					}
				}
				j = k
			}
		}
	}
	return out
}

// densestWindow は、m の画素が一番多く入る learnWindowW x learnWindowH の窓の左上と、その数。
// 同じ数なら右上に近い方
func densestWindow(m []bool) (bx, by, best int) {
	bestKey := math.MinInt
	best = -1
	for y := 0; y+learnWindowH <= LogoCornerH; y++ {
		for x := 0; x+learnWindowW <= LogoCornerW; x++ {
			c := 0
			for yy := y; yy < y+learnWindowH; yy++ {
				for xx := x; xx < x+learnWindowW; xx++ {
					if m[yy*LogoCornerW+xx] {
						c++
					}
				}
			}
			if c > best || (c == best && x-y > bestKey) {
				bx, by, best, bestKey = x, y, c, x-y
			}
		}
	}
	return bx, by, best
}

func round1(v float32) float32 { return float32(math.Round(float64(v)*10) / 10) }
