package server

import (
	"cmp"
	"image"
	"math"
	"slices"
)

// 録画のサムネイルにする場面の選び方（試験的な機能）。
// 選び方をいくつか並べて見比べるためのもので、どれも「ファイルの先頭からの秒数」の候補を出し、
// 画質も見る選び方は、候補のコマを採点して一番よいものを選ぶ（frameScore）。
// 選び方は 1 つずつ要素を足していく形にして、どの要素が効くかを見比べられるようにする

// 選び方の名前。画面はこの順に B, C, D... と並べる（A は EPGStation のサムネイル）
const (
	// コメントの勢いが一番多いところ（画質は見ない）
	pickPeak = "peak"
	// 勢いの多いところの前後から、画質の一番よいコマ
	pickPeakQuality = "peakQuality"
	// ネタバレを避けて、番組の前半だけで勢い＋画質
	pickSpoilerSafe = "spoilerSafe"
	// 番組の 23〜26% と 60〜70%（OP や CM と重なりにくい区間）から、画質の一番よいコマ
	pickFixedRanges = "fixedRanges"
	// 番組の全体（10〜90%）から、画質の一番よいコマ
	pickWholeQuality = "wholeQuality"
)

var pickOrder = []string{pickPeak, pickPeakQuality, pickSpoilerSafe, pickFixedRanges, pickWholeQuality}

const (
	// 勢いを数える区切り（秒）と、勢いを見る幅（秒）
	peakBinSeconds    = 5
	peakWindowSeconds = 20
	// コメントは場面より遅れて付くので、勢いが上がり始めたところからこれだけ前にする
	peakLeadSeconds = 3
	// 番組の最初と最後（開始の「キター」、終わりの「乙」、提供の画面）は勢いを見ない
	peakEdgeRatio   = 0.05
	peakEdgeSeconds = 30
	// 勢いのピーク同士をこれだけ離す
	peakMinGapSeconds = 120
	// これより少ないコメントでは勢いが当てにならない
	peakMinComments = 20
	// 勢いのピークの前後から採点するコマのずれ（秒）
	peakSpreadSeconds = 4
)

// lateStartMs は、番組より録画ファイルがこれ以上短ければ途中から録画したとみなす長さ（web の recordingStart.ts と同じ）
const lateStartMs = 60_000

// recordingStartAt は録画ファイルの先頭の放送時刻（ミリ秒）。web の recordingStartAt と同じ見積もり。
// 普通は番組の開始時刻。番組の途中から録画したときは、終わりまで録ったとみなして終わりから長さを引く
func recordingStartAt(startAt, endAt int64, durationSec float64) int64 {
	if durationSec <= 0 || math.IsNaN(durationSec) || math.IsInf(durationSec, 0) {
		return startAt
	}
	fileMs := int64(durationSec * 1000)
	if fileMs < endAt-startAt-lateStartMs {
		return endAt - fileMs
	}
	return startAt
}

// programSpan は録画ファイルの中の番組の区間（ファイルの先頭からの秒数）
type programSpan struct {
	Start, End float64
}

func (s programSpan) length() float64 { return s.End - s.Start }

// at は番組の ratio（0〜1）の位置
func (s programSpan) at(ratio float64) float64 { return s.Start + s.length()*ratio }

func (s programSpan) clamp(sec float64) float64 { return min(max(sec, s.Start), s.End) }

// spanOf は録画ファイルの中の番組の区間。fileStart は recordingStartAt
func spanOf(startAt, endAt, fileStart int64, durationSec float64) programSpan {
	start := max(0, float64(startAt-fileStart)/1000)
	end := min(durationSec, float64(endAt-fileStart)/1000)
	if end <= start {
		return programSpan{0, max(durationSec, 0)}
	}
	return programSpan{start, end}
}

// commentPeaks は勢い（peakWindowSeconds 秒あたりのコメント数）の多い場面を多い順に n 個まで返す（秒）。
// 場面はその窓の始まりから peakLeadSeconds 前。comments はファイルの先頭からの秒数。
// 番組の最初と最後は見ない。within を渡すと、その区間の中だけで探す
func commentPeaks(comments []float64, span programSpan, within programSpan, n int) []float64 {
	if len(comments) < peakMinComments || n <= 0 {
		return nil
	}
	edge := max(span.length()*peakEdgeRatio, peakEdgeSeconds)
	from, to := max(span.Start+edge, within.Start), min(span.End-edge, within.End)
	if to-from < peakWindowSeconds {
		return nil
	}
	bins := int(math.Ceil((to - from) / peakBinSeconds))
	counts := make([]int, bins)
	for _, c := range comments {
		if c < from || c >= to {
			continue
		}
		counts[min(int((c-from)/peakBinSeconds), bins-1)]++
	}
	// 窓（何区切りか）ごとの数
	width := peakWindowSeconds / peakBinSeconds
	type window struct {
		start float64
		count int
	}
	var windows []window
	sum := 0
	for i := range bins {
		sum += counts[i]
		if i >= width {
			sum -= counts[i-width]
		}
		if i >= width-1 {
			windows = append(windows, window{from + float64(i-width+1)*peakBinSeconds, sum})
		}
	}
	// 数の多い順に、前に選んだものから離れているものを取る。同じ数なら遅い窓にする
	// （短い盛り上がりは幅の中のどこにあっても同じ数になるので、早い窓だと盛り上がりよりかなり前になる）
	slices.SortStableFunc(windows, func(a, b window) int {
		return cmp.Or(cmp.Compare(b.count, a.count), cmp.Compare(b.start, a.start))
	})
	var peaks []float64
	for _, w := range windows {
		if w.count == 0 || len(peaks) >= n {
			break
		}
		if slices.ContainsFunc(peaks, func(p float64) bool { return math.Abs(p-w.start) < peakMinGapSeconds }) {
			continue
		}
		peaks = append(peaks, w.start)
	}
	for i, p := range peaks {
		peaks[i] = span.clamp(p - peakLeadSeconds)
	}
	return peaks
}

// spread は位置の前後のコマの位置（番組の区間に収める）
func spread(positions []float64, span programSpan) []float64 {
	var out []float64
	for _, p := range positions {
		for _, d := range []float64{-peakSpreadSeconds, 0, peakSpreadSeconds} {
			out = append(out, span.clamp(p+d))
		}
	}
	return out
}

// evenly は番組の from〜to（割合）に count 個のコマの位置を等間隔に置く
func evenly(span programSpan, from, to float64, count int) []float64 {
	if count == 1 {
		return []float64{span.at((from + to) / 2)}
	}
	out := make([]float64, count)
	for i := range count {
		out[i] = span.at(from + (to-from)*float64(i)/float64(count-1))
	}
	return out
}

// pickPlan は選び方ごとの、採点するコマの位置。画質を見ない選び方は 1 つだけ
type pickPlan struct {
	Key       string
	Positions []float64
	// Scored なら Positions を採点して一番よいものを選ぶ。そうでなければ先頭をそのまま使う
	Scored bool
	// Unavailable は選べない理由（noComments など）
	Unavailable string
}

// planPicks は選び方ごとに、採点するコマの位置を決める。comments と cm（CM の区間）はファイルの先頭からの秒数。
// 一覧の録画ごとに読むので、コマは合わせて 25 枚くらいまでにする（勢いのピークは選び方どうしで重なる）
func planPicks(span programSpan, comments []float64, cm [][2]float64) []pickPlan {
	plans := make([]pickPlan, 0, len(pickOrder))
	all := commentPeaks(comments, span, span, 2)
	firstHalf := commentPeaks(comments, span, programSpan{span.Start, span.at(0.5)}, 2)
	for _, key := range pickOrder {
		p := pickPlan{Key: key}
		switch key {
		case pickPeak:
			if len(all) > 0 {
				p.Positions = all[:1]
			}
		case pickPeakQuality:
			p.Positions, p.Scored = spread(all, span), true
		case pickSpoilerSafe:
			p.Positions, p.Scored = spread(firstHalf, span), true
		case pickFixedRanges:
			p.Positions = avoidCM(append(evenly(span, 0.23, 0.26, 2), evenly(span, 0.60, 0.70, 3)...), cm)
			p.Scored = true
		case pickWholeQuality:
			p.Positions, p.Scored = avoidCM(evenly(span, 0.10, 0.90, 6), cm), true
		}
		if len(p.Positions) == 0 {
			p.Unavailable = "noComments"
		}
		plans = append(plans, p)
	}
	return plans
}

// cmMarginSeconds は CM の区間の前後で、CM の場面とみなす幅（区間の端は数秒ずれることがある）
const cmMarginSeconds = 3

// avoidCM は positions から CM の区間（前後 cmMarginSeconds を含む）にあるものを外す。
// 全部が CM なら外さない（何も選べないよりはよい）
func avoidCM(positions []float64, cm [][2]float64) []float64 {
	out := slices.DeleteFunc(slices.Clone(positions), func(p float64) bool {
		return slices.ContainsFunc(cm, func(r [2]float64) bool {
			return p >= r[0]-cmMarginSeconds && p <= r[1]+cmMarginSeconds
		})
	})
	if len(out) == 0 {
		return positions
	}
	return out
}

// --- コマの採点 ---

const (
	// 単色とみなす輝度の標準偏差
	solidStdDev = 12
	// 黒・白とみなす平均輝度
	darkMean   = 28
	brightMean = 228
	// 画面の端の帯（L 字・額縁・レターボックス）を見る幅の割合と、一様とみなす標準偏差
	borderRatio  = 0.08
	borderStdDev = 6
	// エッジとみなす輝度の差
	edgeThreshold = 40
)

// frameScore はサムネイルとしての見栄えの点数（高いほどよい）。KonomiTV の選び方を参考に、
// 明暗の幅・コントラスト・シャープさ・情報量（エッジとエントロピー）を足し、単色・暗すぎ・明るすぎ・画面の端の一様な帯を引く
func frameScore(img image.Image) float64 {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 8 || h < 8 {
		return math.Inf(-1)
	}
	luma := make([]float64, w*h)
	for y := range h {
		for x := range w {
			r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			luma[y*w+x] = (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(bl)) / 257
		}
	}
	mean, std := meanStd(luma)

	// コントラスト（下位 5% と上位 5% の差）とエントロピー
	var hist [256]int
	for _, v := range luma {
		hist[min(int(v), 255)]++
	}
	total := float64(len(luma))
	low, high, acc := 0, 255, 0
	for i, c := range hist {
		acc += c
		if float64(acc) >= total*0.05 {
			low = i
			break
		}
	}
	acc = 0
	for i := 255; i >= 0; i-- {
		acc += hist[i]
		if float64(acc) >= total*0.05 {
			high = i
			break
		}
	}
	contrast := float64(high - low)
	entropy := 0.0
	for _, c := range hist {
		if c > 0 {
			p := float64(c) / total
			entropy -= p * math.Log2(p)
		}
	}

	// シャープさ（ラプラシアンの絶対値の平均）とエッジの割合
	sharp, edges := 0.0, 0
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			c := luma[y*w+x]
			lap := luma[(y-1)*w+x] + luma[(y+1)*w+x] + luma[y*w+x-1] + luma[y*w+x+1] - 4*c
			sharp += math.Abs(lap)
			if math.Abs(luma[y*w+x+1]-luma[y*w+x-1])+math.Abs(luma[(y+1)*w+x]-luma[(y-1)*w+x]) > edgeThreshold {
				edges++
			}
		}
	}
	inner := float64((w - 2) * (h - 2))
	sharp /= inner
	edgeDensity := float64(edges) / inner

	score := min(std/50, 1.5)*30 +
		contrast/255*20 +
		min(sharp/12, 1)*25 +
		closeness(edgeDensity, 0.15, 0.12)*20 +
		closeness(entropy, 7, 2.5)*25

	if std < solidStdDev {
		score -= 100
	}
	if mean < darkMean || mean > brightMean {
		score -= 40
	}
	if uniformBorders(luma, w, h) >= 2 {
		score -= 40
	}
	return score
}

// closeness は v が target に近いほど 1、tolerance 以上離れたら 0
func closeness(v, target, tolerance float64) float64 {
	return max(0, 1-math.Abs(v-target)/tolerance)
}

func meanStd(values []float64) (float64, float64) {
	if len(values) == 0 {
		return 0, 0
	}
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	mean := sum / float64(len(values))
	sq := 0.0
	for _, v := range values {
		sq += (v - mean) * (v - mean)
	}
	return mean, math.Sqrt(sq / float64(len(values)))
}

// uniformBorders は画面の上下左右の端のうち、一様な帯（黒帯・L 字・額縁）になっている辺の数
func uniformBorders(luma []float64, w, h int) int {
	bw, bh := max(1, int(float64(w)*borderRatio)), max(1, int(float64(h)*borderRatio))
	region := func(x0, y0, x1, y1 int) []float64 {
		out := make([]float64, 0, (x1-x0)*(y1-y0))
		for y := y0; y < y1; y++ {
			out = append(out, luma[y*w+x0:y*w+x1]...)
		}
		return out
	}
	n := 0
	for _, r := range [][]float64{
		region(0, 0, w, bh), region(0, h-bh, w, h), region(0, 0, bw, h), region(w-bw, 0, w, h),
	} {
		if _, std := meanStd(r); std < borderStdDev {
			n++
		}
	}
	return n
}
