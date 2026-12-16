package cmsignal

import (
	"math"
	"slices"
)

// CM の区間の見分け方。録画から取り出した手がかり（無音・局ロゴ・局のウォーターマーク）から CM の区間を決める。
// 見分け方は D（局ロゴが消えたところのうち、15 秒おきの無音と重なるところ）と、
// E（D に、録画の先頭の前の枠の CM の残りを足したもの）。録画は E を使う。
// 時刻はどれも秒（録画はファイルの先頭から）。
//
// 実際の録画（地デジの TS）で確かめたこと:
//   - CM の切れ目には 0.6〜1.4 秒の無音（-50dB 以下）があり、15 秒（ときどき 30 秒）おきに並ぶ
//   - CM の入りには 5 秒おきの長い無音があり、そのあとに 15 秒の倍数に並ばない番宣が 2 分ほど続くことがある
//   - 0.8 秒以上の無音は番組の本編にはほぼなく、CM の前後にだけある
//   - 録画は CM の途中から始まることがある
//   - 実況コメントの勢いでは見分けられない（勢いが落ちる理由が CM に限らない）
//   - シーンチェンジも条件にしても、TS では無音だけと同じになり、キーフレームの少ない mp4 では
//     切れ目を取りこぼす（手がかりとして取り出しているが、ここでは使わない）
//   - CM と番宣の間は局ロゴが消える。ただしニュースや情報番組では、本編の中でもロゴが短く消える
//     （VTR や中継）ので、ロゴだけでは CM と見分けられないことがある
//   - 15 秒おきの無音だけだと、CM の入りの番宣（15 秒の倍数に並ばない）や、切れ目の無音が
//     見つからない CM を取りこぼし、本編の中の無音を CM にすることがある。ロゴと合わせると両方が減る
//
// 無音だけの見分け方、無音を前後の長い無音まで広げる見分け方、ロゴだけの見分け方も試したが、
// どれも上の取りこぼしか誤検出が残るので、D・E に決めた。
// 実際の録画で人が確かめた CM の範囲と合うことを確かめている（detect_test.go）。
//
// はじめは画面（TypeScript）で決めていたものを移したので、数の丸め方と並びの切り出し方は
// JavaScript と同じにしてある（jsRound・jsSlice）。変えると区間の端が変わる

// Span は from〜to 秒
type Span struct {
	From float64 `json:"from"`
	To   float64 `json:"to"`
}

const (
	// CM の切れ目とみなす無音の長さ（秒）
	detBoundaryMin = 0.3
	detBoundaryMax = 3.0
	// CM 1 本の長さ（秒）と、切れ目の間隔として許すずれ（秒）。間隔は 15 秒の 1〜4 倍
	detCMUnit        = 15.0
	detCMTolerance   = 0.6
	detCMMaxMultiple = 4
	// 続けてこれだけの切れ目が並んだら CM とみなす（CM 2 本分）
	detMinBoundaries = 3
	// ロゴの度合いをならす幅（秒。中央値を取る）
	detLogoSmooth = 5
	// ロゴがないとみなす度合い（上位 25% の度合いに対する割合）
	detLogoAbsentRatio = 0.5
	// ロゴがない区間とみなす長さ（秒）と、つなげる隙間（秒）
	detLogoAbsentMin = 10
	detLogoJoinGap   = 5.0
	// CM とみなす、ロゴがない区間の長さ（秒）
	detLogoCMMin = 30.0
	// ロゴの消えた・出た時刻から、これ以内の切れ目の無音に合わせる（秒）
	detSnap = 8.0
	// ロゴのない区間が対象の区間の端からこれ以内なら、端まで消えているとみなす（秒）
	detLogoEdge = 10.0
	// 15 秒おきの無音が対象の区間の端からこれ以内なら端まで広げる（秒）
	detCombinedEdge = 60.0
	// ロゴがない区間がこれより長ければ、CM が 1 回で続いているとはみなさない（秒。番組の中のコーナーなど）
	detLogoCMMax = 480.0
	// 15 秒おきの無音が並ばなくても、ロゴがないこの長さ（秒）の区間の両端が切れ目の無音で、
	// 両端の間が 15 秒の倍数（detCMPairTolerance 秒のずれまで）なら CM にする（90 秒と 30 秒の CM など）
	detPairCMMin       = 45.0
	detPairCMMax       = 180.0
	detCMPairTolerance = 1.0
	// ロゴの消えた・出たところから、これ以内（秒）にある 15 秒おきの無音の端に CM の端を合わせる
	detChainReach = 25.0
	// ロゴがはっきり出ているとみなす度合い（上位 25% の度合いに対する割合）
	detLogoClearRatio = 0.7
	// 見分けた CM の間がこれ以内なら、1 回の CM としてつなげる（秒。CM 1 本より短い）
	detCombinedJoinGap = 15.0
	// 録画は番組の数秒前から始まるので、先頭のこれ以内（秒）にある切れ目の無音までは前の枠の CM とみなす。
	// 切れ目の無音は detHeadSilenceMin 秒以上のもの
	detHeadMax        = 10.0
	detHeadSilenceMin = 0.5
	// ウォーターマークが CM の中でほぼ出ていないとみなす度合いと、戻ったとみなす度合い
	detWatermarkOff = 0.1
	detWatermarkOn  = 0.4
	// ウォーターマークが戻ったところで CM を詰めるのは、CM の終わりからこれ以内（秒）。
	// 始まりは詰めない（CM に入ってもしばらくウォーターマークが残る局がある）
	detWatermarkReach = 30.0
	// ウォーターマークが戻る直前に、これだけ（秒）出ていなければ、CM から切り替わったとみなす
	detWatermarkBefore = 10.0
	// ウォーターマークが戻ったとみなすのに、戻ってから見る長さ（秒）
	detWatermarkAfter = 3.0
)

// jsRound は JavaScript の Math.round（.5 は大きい方へ）
func jsRound(x float64) float64 { return math.Floor(x + 0.5) }

// isCMGap は切れ目の間隔 gap（秒）が 15 秒の 1〜4 倍か
func isCMGap(gap float64) bool {
	m := jsRound(gap / detCMUnit)
	return m >= 1 && m <= detCMMaxMultiple && math.Abs(gap-m*detCMUnit) <= detCMTolerance
}

// cmBoundaries は CM の切れ目の候補（無音の真ん中の時刻、時刻順）。minDuration 秒以上の無音を使う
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

// chainBoundaries は、切れ目が 15 秒の倍数の間隔で detMinBoundaries 個以上続くところを CM にする。
// 間隔が合わない切れ目（CM の中の無音など）は飛ばして、次に合うものへつなぐ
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

// mergeSpans は、重なる・gap 秒以内で接する区間をつなげる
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

// percentileOf は、並べ替えた sorted の p パーセンタイル（間を線形に補う）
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

// logoAbsentRuns はロゴがない区間（秒。対象の区間の先頭から）。度合いをならしてから、上位 25% の度合いの半分を
// 下回るところを detLogoAbsentMin 秒以上続くものだけ返す。ロゴが見つからなければ空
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

// joinRuns は、隙間が detLogoJoinGap 秒以内の区間をつなげる（CM の切れ目で一瞬ロゴが映るなど）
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

// watermarkMedian は wm の from〜to 秒（対象の区間の時刻）の度合いの中央値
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

// watermarkReturnsAt は、局のウォーターマークが from〜to 秒の間は出ておらず、to 秒ではっきり戻ったか（CM が to 秒まで続いた）
func watermarkReturnsAt(wm []float64, span Span, from, to float64) bool {
	return len(wm) > 0 && watermarkMedian(wm, span, from, to) <= detWatermarkOff &&
		watermarkMedian(wm, span, to, to+detWatermarkAfter) >= detWatermarkOn
}

// tailCM は、録画の終わりまでロゴが消えている区間が、録画の終わりで切れた CM か。録画の終わりは切れ目の無音に
// ならないので、15 秒おきの無音が detMinBoundaries 個に届かないことがある。始まりの切れ目から 15 秒の倍数の位置に
// もう 1 つ切れ目があり、局のウォーターマークも（あれば）消えていれば CM とみなす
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
			// 長いロゴなしの区間の端は当てにしないので、15 秒おきの無音のすぐそばの切れ目にだけ合わせる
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
		// ロゴの消えた・出たところの切れ目があればそこを端にする
		cmFrom := math.Min(start, first)
		if okS {
			cmFrom = snappedStart
		}
		cmTo := math.Max(end, last)
		if okE {
			cmTo = snappedEnd
		}
		// 15 秒おきの無音の端が近くにあれば、そちらに合わせる。
		// ロゴが消えたままでも、15 秒おきの無音より外は提供やオープニングのことが多い。
		// 15 秒おきの無音がロゴの消える前から始まっていても、その間にロゴがはっきり出ていなければ CM
		var near []Span
		for _, c := range chains {
			if c.From < to+detChainReach && c.To > from-detChainReach {
				near = append(near, c)
			}
		}
		if len(near) > 0 {
			chainFrom, chainTo := near[0].From, near[len(near)-1].To
			// 録画の端までロゴが消えていれば、端の切れ目は録れていないので縮めない
			if !atStart && math.Abs(chainFrom-cmFrom) <= detChainReach {
				if chainFrom > cmFrom || !logoClear(chainFrom, cmFrom) {
					cmFrom = chainFrom
				}
			}
			if !atEnd && math.Abs(chainTo-cmTo) <= detChainReach {
				// 局のウォーターマークが CM の終わりまで消えていて、そこで戻っていれば、縮めない（CM がそこまで続いた）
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

// headCM は録画の先頭の、前の枠の CM の残り。先頭から detHeadMax 秒以内に切れ目の無音があり、そこまでロゴが
// 消えていれば、先頭からその無音までを CM にする。録画の始まりの余白（数秒）が前の枠の CM にかかったもの。
// 録画の終わりの余白は 1〜2 秒ほどで、切れ目の無音にもかかっていないので見ない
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

// trimByWatermark は、CM の終わりの近くで局のウォーターマークが戻っていれば、そこまで CM を詰める
// （提供やオープニングでは番組ロゴが消えたままでも、局のウォーターマークは出ている）。戻る直前にほぼ 0 のときだけ使う
// （テロップで隠れる番組では、0 と 1 の間で揺れて当てにならない）
func trimByWatermark(ranges []Span, wm []float64, span Span) []Span {
	out := slices.Clone(ranges)
	if len(wm) == 0 {
		return out
	}
	at := func(t float64) float64 { return valueAt(wm, int(math.Floor(t-span.From))) }
	for i, r := range out {
		// 終わりの端から内側へ、ウォーターマークが出ている間をたどる
		cut := r.To
		for t := math.Ceil(r.To) - 1; t > r.To-detWatermarkReach && at(t) >= detWatermarkOn; t-- {
			cut = t
		}
		// 戻る直前は出ていない（CM からはっきり切り替わった）ときだけ詰める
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
