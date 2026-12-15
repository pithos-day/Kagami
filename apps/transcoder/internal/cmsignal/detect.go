package cmsignal

import (
	"math"
	"slices"
)

// CM の区間の見分け方 D（combined）と E（combinedEdges）。画面（apps/web/src/lib/cmDetect.ts）と同じ。
// 画面は見比べるために見分け方を切り替えるが、ここでは見ている人がいなくても CM を集めるのに使う。
// 画面と同じ結果になることを、実際の録画の手がかりで確かめている（detect_test.go）。
// 決め方を変えるときは、両方を変える。時刻はどれも秒

// Span は from〜to 秒
type Span struct {
	From float64 `json:"from"`
	To   float64 `json:"to"`
}

const (
	detBoundaryMin     = 0.3
	detBoundaryMax     = 3.0
	detCMUnit          = 15.0
	detCMTolerance     = 0.6
	detCMMaxMultiple   = 4
	detMinBoundaries   = 3
	detLogoSmooth      = 5
	detLogoAbsentRatio = 0.5
	detLogoAbsentMin   = 10
	detLogoJoinGap     = 5.0
	detLogoCMMin       = 30.0
	detSnap            = 8.0
	detLogoEdge        = 10.0
	detCombinedEdge    = 60.0
	detLogoCMMax       = 480.0
	detPairCMMin       = 45.0
	detPairCMMax       = 180.0
	detCMPairTolerance = 1.0
	detChainReach      = 25.0
	detLogoClearRatio  = 0.7
	detCombinedJoinGap = 15.0
	detHeadMax         = 10.0
	detHeadSilenceMin  = 0.5
	detWatermarkOff    = 0.1
	detWatermarkOn     = 0.4
	detWatermarkReach  = 30.0
	detWatermarkBefore = 10.0
	detWatermarkAfter  = 3.0
)

// jsRound は JavaScript の Math.round（.5 は大きい方へ）
func jsRound(x float64) float64 { return math.Floor(x + 0.5) }

func isCMGap(gap float64) bool {
	m := jsRound(gap / detCMUnit)
	return m >= 1 && m <= detCMMaxMultiple && math.Abs(gap-m*detCMUnit) <= detCMTolerance
}

func cmBoundaries(silences [][2]float64, minDuration float64) []float64 {
	var out []float64
	for _, s := range silences {
		if d := s[1] - s[0]; d >= minDuration && d <= detBoundaryMax {
			out = append(out, (s[0]+s[1])/2)
		}
	}
	slices.Sort(out)
	return out
}

func chainBoundaries(b []float64) []Span {
	var ranges []Span
	used := map[int]bool{}
	for i := range b {
		if used[i] {
			continue
		}
		chain := []int{i}
		for last := i; ; {
			next := -1
			for j := last + 1; j < len(b); j++ {
				gap := b[j] - b[last]
				if gap > detCMUnit*detCMMaxMultiple+detCMTolerance {
					break
				}
				if isCMGap(gap) {
					next = j
					break
				}
			}
			if next < 0 {
				break
			}
			chain = append(chain, next)
			last = next
		}
		if len(chain) < detMinBoundaries {
			continue
		}
		for _, k := range chain {
			used[k] = true
		}
		ranges = append(ranges, Span{b[chain[0]], b[chain[len(chain)-1]]})
	}
	return mergeSpans(ranges, 1)
}

func mergeSpans(spans []Span, gap float64) []Span {
	sorted := slices.Clone(spans)
	slices.SortStableFunc(sorted, func(a, b Span) int {
		switch {
		case a.From < b.From:
			return -1
		case a.From > b.From:
			return 1
		}
		return 0
	})
	var out []Span
	for _, s := range sorted {
		if n := len(out); n > 0 && s.From <= out[n-1].To+gap {
			out[n-1].To = math.Max(out[n-1].To, s.To)
		} else {
			out = append(out, s)
		}
	}
	return out
}

func percentileOf(sorted []float64, p float64) float64 {
	i := p / 100 * float64(len(sorted)-1)
	lo := int(math.Floor(i))
	hi := min(lo+1, len(sorted)-1)
	return sorted[lo] + (sorted[hi]-sorted[lo])*(i-float64(lo))
}

func sortedCopy(v []float64) []float64 {
	s := slices.Clone(v)
	slices.Sort(s)
	return s
}

// jsSlice は JavaScript の Array.prototype.slice（負の位置は末尾から数える）
func jsSlice(v []float64, start, end int) []float64 {
	n := len(v)
	norm := func(i int) int {
		if i < 0 {
			return max(n+i, 0)
		}
		return min(i, n)
	}
	s, e := norm(start), norm(end)
	if s >= e {
		return nil
	}
	return v[s:e]
}

func logoAbsentRuns(logo []float64) []Span {
	if len(logo) == 0 {
		return nil
	}
	half := detLogoSmooth / 2
	smoothed := make([]float64, len(logo))
	w := make([]float64, 0, detLogoSmooth)
	for i := range logo {
		w = w[:0]
		for k := i - half; k <= i+half; k++ {
			w = append(w, logo[min(max(k, 0), len(logo)-1)])
		}
		slices.Sort(w)
		smoothed[i] = w[half]
	}
	threshold := percentileOf(sortedCopy(smoothed), 75) * detLogoAbsentRatio
	var runs []Span
	start := -1
	for i := 0; i <= len(smoothed); i++ {
		absent := i < len(smoothed) && smoothed[i] < threshold
		if absent && start < 0 {
			start = i
		}
		if !absent && start >= 0 {
			if i-start >= detLogoAbsentMin {
				runs = append(runs, Span{float64(start), float64(i)})
			}
			start = -1
		}
	}
	return runs
}

// snapTo は t から detSnap 秒以内でいちばん近い切れ目
func snapTo(t float64, boundaries []float64) (float64, bool) {
	best, ok := 0.0, false
	for _, b := range boundaries {
		if math.Abs(b-t) <= detSnap && (!ok || math.Abs(b-t) < math.Abs(best-t)) {
			best, ok = b, true
		}
	}
	return best, ok
}

func joinRuns(runs []Span) []Span {
	var out []Span
	for _, r := range runs {
		if n := len(out); n > 0 && r.From-out[n-1].To <= detLogoJoinGap {
			out[n-1].To = r.To
		} else {
			out = append(out, r)
		}
	}
	return out
}

// valueAt は v の i 番目（範囲の外は 0）
func valueAt(v []float64, i int) float64 {
	if i < 0 || i >= len(v) {
		return 0
	}
	return v[i]
}

func watermarkMedian(wm []float64, span Span, from, to float64) float64 {
	var v []float64
	for t := math.Floor(from); t < to; t++ {
		v = append(v, valueAt(wm, int(math.Floor(t-span.From))))
	}
	if len(v) == 0 {
		return 0
	}
	slices.Sort(v)
	return percentileOf(v, 50)
}

func watermarkReturnsAt(wm []float64, span Span, from, to float64) bool {
	return len(wm) > 0 && watermarkMedian(wm, span, from, to) <= detWatermarkOff &&
		watermarkMedian(wm, span, to, to+detWatermarkAfter) >= detWatermarkOn
}

func tailCM(start float64, boundaries, wm []float64, span Span) bool {
	if span.To-start < detPairCMMin {
		return false
	}
	found := false
	for _, b := range boundaries {
		if b > start && b < span.To && isCMGap(b-start) {
			found = true
			break
		}
	}
	return found && (len(wm) == 0 || watermarkMedian(wm, span, start, span.To) <= detWatermarkOff)
}

// combinedCM は、ロゴが消えている区間を CM の候補にし、切れ目（無音）の並びで端を決める。
// ロゴが detLogoCMMin 秒以上消えている区間ごとに、次の 3 つのどれかで CM の区間を決める。
//   - 区間に 15 秒おきの切れ目の並び（chains）がない: 両端を切れ目に合わせ、長さが 15 秒の倍数の CM なら残す。
//     終わりが切れ目に合わず、録画の終わりまで消えているなら、録画の終わりで切れた CM か（tailCM）を見る
//   - detLogoCMMax 秒より長い（CM が 1 回で続いているとはみなさない。番組の中のコーナーなど）: 切れ目の並びそのものを CM とする
//   - それ以外: 端を切れ目に合わせ（合わなければ切れ目の並びの端）、近くの切れ目の並びの端まで広げるか縮める。
//     広げるのは、広げる区間にロゴがはっきり出ていないときだけ。終わりを縮めるのは、縮める区間でウォーターマークが
//     消えていて、そのすぐあとに戻っている（そこが CM の終わり）ときを除く
//
// 最後に、近い区間をつなぐ
func combinedCM(logo, wm []float64, chains []Span, boundaries []float64, span Span) []Span {
	runs := logoAbsentRuns(logo)
	var high float64
	if len(logo) > 0 {
		high = percentileOf(sortedCopy(logo), 75)
	}
	logoClear := func(from, to float64) bool {
		v := sortedCopy(jsSlice(logo, int(math.Floor(from-span.From)), int(math.Ceil(to-span.From))))
		return len(v) > 0 && percentileOf(v, 50) >= high*detLogoClearRatio
	}
	var out []Span
	for _, r := range joinRuns(runs) {
		if r.To-r.From < detLogoCMMin {
			continue
		}
		from, to := span.From+r.From, span.From+r.To
		atStart := from-span.From <= detLogoEdge
		atEnd := span.To-to <= detLogoEdge
		var inside []Span
		for _, c := range chains {
			if c.From < to+detSnap && c.To > from-detSnap {
				inside = append(inside, Span{math.Max(c.From, from-detSnap), math.Min(c.To, to+detSnap)})
			}
		}
		if len(inside) == 0 {
			start, okS := snapTo(from, boundaries)
			end, okE := snapTo(to, boundaries)
			if !okS {
				continue
			}
			if !okE {
				if atEnd && tailCM(start, boundaries, wm, span) {
					out = append(out, Span{start, span.To})
				}
				continue
			}
			length := end - start
			m := jsRound(length / detCMUnit)
			if length >= detPairCMMin && length <= detPairCMMax && math.Abs(length-m*detCMUnit) <= detCMPairTolerance {
				out = append(out, Span{start, end})
			}
			continue
		}
		first, last := inside[0].From, inside[len(inside)-1].To
		snappedStart, okS := snapTo(from, boundaries)
		snappedEnd, okE := snapTo(to, boundaries)
		start := first
		if okS {
			start = snappedStart
		} else if atStart && first-span.From <= detCombinedEdge {
			start = span.From
		}
		end := last
		if okE {
			end = snappedEnd
		} else if atEnd && span.To-last <= detCombinedEdge {
			end = span.To
		}
		if to-from > detLogoCMMax {
			base := len(out)
			out = append(out, inside...)
			if first-start <= detSnap {
				out[base].From = math.Min(start, first)
			}
			if end-last <= detSnap {
				out[len(out)-1].To = math.Max(end, last)
			}
			continue
		}
		cmFrom := math.Min(start, first)
		if okS {
			cmFrom = snappedStart
		}
		cmTo := math.Max(end, last)
		if okE {
			cmTo = snappedEnd
		}
		var near []Span
		for _, c := range chains {
			if c.From < to+detChainReach && c.To > from-detChainReach {
				near = append(near, c)
			}
		}
		if len(near) > 0 {
			chainFrom, chainTo := near[0].From, near[len(near)-1].To
			if !atStart && math.Abs(chainFrom-cmFrom) <= detChainReach {
				if chainFrom > cmFrom || !logoClear(chainFrom, cmFrom) {
					cmFrom = chainFrom
				}
			}
			if !atEnd && math.Abs(chainTo-cmTo) <= detChainReach {
				var shrink bool
				if chainTo < cmTo {
					shrink = !watermarkReturnsAt(wm, span, chainTo, cmTo)
				} else {
					shrink = !logoClear(cmTo, chainTo)
				}
				if shrink {
					cmTo = chainTo
				}
			}
		}
		out = append(out, Span{cmFrom, cmTo})
	}
	return mergeSpans(out, detCombinedJoinGap)
}

func headCM(silences [][2]float64, logo []float64, span Span) []Span {
	var b []float64
	for _, s := range silences {
		if d := s[1] - s[0]; d >= detHeadSilenceMin && d <= detBoundaryMax {
			b = append(b, (s[0]+s[1])/2)
		}
	}
	slices.Sort(b)
	i := slices.IndexFunc(b, func(t float64) bool { return t > span.From })
	if i < 0 || b[i]-span.From > detHeadMax || len(logo) == 0 {
		return nil
	}
	silence := b[i]
	head := sortedCopy(jsSlice(logo, 0, int(math.Floor(silence-span.From))))
	threshold := percentileOf(sortedCopy(logo), 75) * detLogoAbsentRatio
	if len(head) == 0 || percentileOf(head, 50) >= threshold {
		return nil
	}
	return []Span{{span.From, silence}}
}

func trimByWatermark(ranges []Span, wm []float64, span Span) []Span {
	out := slices.Clone(ranges)
	if len(wm) == 0 {
		return out
	}
	at := func(t float64) float64 { return valueAt(wm, int(math.Floor(t-span.From))) }
	for i, r := range out {
		cut := r.To
		for t := math.Ceil(r.To) - 1; t > r.To-detWatermarkReach && at(t) >= detWatermarkOn; t-- {
			cut = t
		}
		if cut >= r.To || cut-r.From < detWatermarkReach ||
			watermarkMedian(wm, span, cut-detWatermarkBefore, cut) > detWatermarkOff {
			continue
		}
		out[i] = Span{r.From, cut}
	}
	return out
}

// DetectCM は見分け方 D（edges が true なら E）で CM の区間を決める。
// span は対象の区間、logo・watermark は span.From から 1 秒ごとの度合い（なければ空）。
// lateStart は録画が番組の途中から始まっている（先頭の前の枠の CM を足さない）
func DetectCM(silences [][2]float64, logo, watermark []float64, span Span, edges, lateStart bool) []Span {
	boundaries := cmBoundaries(silences, detBoundaryMin)
	chains := chainBoundaries(boundaries)
	d := trimByWatermark(combinedCM(logo, watermark, chains, boundaries, span), watermark, span)
	if !edges {
		return d
	}
	if !lateStart {
		d = append(d, headCM(silences, logo, span)...)
	}
	return mergeSpans(d, detCombinedJoinGap)
}
