package cmlibrary

import (
	"math"
	"slices"

	"github.com/pithos-day/kagami/apps/transcoder/internal/cmsignal"
)

const (
	// CM 1 本の長さは 15 秒の倍数（1〜8 倍）。区切りの無音の間隔として許すずれ（秒）
	unitSeconds     = 15.0
	unitMaxMultiple = 8
	unitTolerance   = 0.7
	// 区切りの無音を探すのは、前の区切りからこの秒数より後
	unitMinGap = 5.0
	// 録画の端からこの秒数以内にかかる CM は使わない（録画の始まり・終わりで切れていることがある）
	unitEdge = 1.0
)

// Units は CM の区間（見分け方 E）を、中の無音で CM 1 本ずつに切る。
// 区間の始まりから、15 秒の倍数だけ離れた無音を順にたどる。たどれないところ（番宣など）は飛ばす。
// duration は録画の長さ（秒）
func Units(ranges []cmsignal.Span, silences [][2]float64, duration float64) []cmsignal.Span {
	var mids []float64
	for _, s := range silences {
		mids = append(mids, (s[0]+s[1])/2)
	}
	slices.Sort(mids)
	var units []cmsignal.Span
	for _, r := range ranges {
		pts := []float64{r.From}
		for _, m := range mids {
			if r.From+1 < m && m < r.To-1 {
				pts = append(pts, m)
			}
		}
		pts = append(pts, r.To)
		cur := r.From
		for {
			next, ok := nextBoundary(pts, cur)
			if !ok {
				// 15 秒の倍数の無音がなければ、次の無音からたどり直す
				i := slices.IndexFunc(pts, func(b float64) bool { return b > cur+1 })
				if i < 0 {
					break
				}
				cur = pts[i]
				continue
			}
			if cur >= unitEdge && next <= duration-unitEdge {
				units = append(units, cmsignal.Span{From: cur, To: next})
			}
			cur = next
		}
	}
	return units
}

// nextBoundary は cur から 15 秒の倍数だけ離れた、いちばん近い区切り
func nextBoundary(pts []float64, cur float64) (float64, bool) {
	for _, b := range pts {
		if b <= cur+unitMinGap {
			continue
		}
		d := b - cur
		if d > unitSeconds*unitMaxMultiple+unitTolerance*2 {
			break
		}
		k := math.Round(d / unitSeconds)
		if k >= 1 && k <= unitMaxMultiple && math.Abs(d-unitSeconds*k) <= unitTolerance {
			return b, true
		}
	}
	return 0, false
}
