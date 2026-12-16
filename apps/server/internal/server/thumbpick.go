package server

import (
	"image"
	"math"
	"slices"
)

// 録画のサムネイルにする場面の位置の決め方と、コマの採点（thumbnail_scene.go が使う）

// lateStartMs は、番組より録画ファイルがこれ以上短ければ途中から録画したとみなす長さ（web の recordingStart.ts と同じ）
const lateStartMs = 60_000

// recordingStartAt は録画ファイルの先頭の放送時刻（ミリ秒）。web の recordingStartAt と同じ見積もり。
// 普通は番組の開始時刻。番組の途中から録画したときは、終わりまで録ったとみなして終わりから長さを引く。
// 録画中なら recordingAt（長さを測った時刻、ミリ秒）が録画の終わりなので、そこから長さを引く。録画中でなければ 0
func recordingStartAt(startAt, endAt int64, durationSec float64, recordingAt int64) int64 {
	if durationSec <= 0 || math.IsNaN(durationSec) || math.IsInf(durationSec, 0) {
		return startAt
	}
	fileMs := int64(durationSec * 1000)
	if recordingAt > 0 {
		if start := recordingAt - fileMs; start-startAt >= lateStartMs {
			return start
		}
		return startAt
	}
	if fileMs < endAt-startAt-lateStartMs {
		return endAt - fileMs
	}
	return startAt
}

// fileStartAt は録画ファイルの先頭の放送時刻（ミリ秒）。web の fileStartAt と同じ決め方。
// エンコードのときに記録した時刻があればそれを、なければ recordingStartAt の見積もりを使う
func (srv *Server) fileStartAt(recordedID, videoFileID, startAt, endAt int64, durationSec float64, recordingAt int64) int64 {
	if a, ok := srv.store.Archive(recordedID); ok {
		switch {
		case videoFileID == a.EncodedVideoFileID && a.EncodedStartAt != 0:
			return a.EncodedStartAt
		case videoFileID == a.TSVideoFileID && a.TSStartAt != 0:
			return a.TSStartAt
		}
	}
	return recordingStartAt(startAt, endAt, durationSec, recordingAt)
}

// startedLate は番組の途中から録れた録画ファイルか（録画の先頭の、前の枠の CM の残りを CM にしない）
func startedLate(startAt, fileStart int64) bool { return fileStart-startAt >= lateStartMs }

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

// scenePositions は採点するコマの位置。番組の 23〜26% と 60〜70%（OP や CM と重なりにくい区間）の 5 か所から、
// CM の区間（cm。ファイルの先頭からの秒数）の場面を外す
func scenePositions(span programSpan, cm [][2]float64) []float64 {
	return avoidCM(append(evenly(span, 0.23, 0.26, 2), evenly(span, 0.60, 0.70, 3)...), cm)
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
