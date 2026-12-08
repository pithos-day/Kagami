// Package cmprint は CM の音の指紋（試験的な機能）。
//
// 同じ CM は何度も流れるので、録画から切り出した CM 1 本ずつの音の指紋を集めておき、ライブの音と照らし合わせれば、
// CM が流れ始めてすぐに CM と分かる。指紋は音そのものではなく、スペクトルの山を 2 つずつ組にしたハッシュと
// その時刻の並び（音量の違いや再エンコードに強い）。
//
// 実際の録画（民放 19 本・11 時間）で確かめたこと:
//   - CM 1 本ずつを、ほかの録画の音の中から見つけられる。流れ始めてから 1 秒足らずで、そろった票が十分に集まる
//   - 違う録画どうしで、本編を CM と取り違えることはほとんどない（番宣や、CM と同じ曲を除く）
package cmprint

import (
	"cmp"
	"math"
	"math/cmplx"
	"slices"
)

const (
	// SampleRate は指紋を作る音のサンプリング周波数（モノラル）
	SampleRate = 8000
	// Version は指紋の作り方の版。変えたら、集めた指紋は作り直す
	Version = 1

	fftSize = 512
	hop     = 128 // 16ms
	// FramesPerSecond は指紋の時刻の単位（1 秒あたりのコマ）
	FramesPerSecond = float64(SampleRate) / hop
	binLo, binHi    = 8, 240 // 250Hz〜3750Hz
	bins            = binHi - binLo
	// 山を探す近所の大きさ（コマ, ビン）
	peakT, peakF = 15, 15
	// 周りの中央値よりこれだけ（log）大きいものだけを山にする
	peakAbove = 2.0
	peakMin   = -6.907755278982137 // log(1e-3)
	// 1 秒あたりの山の数の上限
	peaksPerSec = 30
	// 1 つの時刻の山から組にする数の上限と、組にする相手を探す範囲
	fanout       = 12
	pairLookhead = 39
	dtMin, dtMax = 2, 63
	dfMax        = 63
)

// Hash は山の組（周波数 2 つと時刻の差）と、組の始まりの時刻（コマ）
type Hash struct {
	Hash uint32
	T    int32
}

// FromPCM は 16bit のモノラル（SampleRate）の音の指紋
func FromPCM(pcm []int16) []Hash {
	x := make([]float32, len(pcm))
	for i, v := range pcm {
		x[i] = float32(v) / 32768
	}
	return hashes(peaks(spectrogram(x)))
}

var window = func() []float64 {
	w := make([]float64, fftSize)
	for i := range w {
		// numpy.hanning と同じ（両端が 0）
		w[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(fftSize-1))
	}
	return w
}()

// spectrogram はコマごとの、binLo〜binHi の振幅の log
func spectrogram(x []float32) [][]float32 {
	n := 1 + (len(x)-fftSize)/hop
	if len(x) < fftSize {
		return nil
	}
	out := make([][]float32, n)
	buf := make([]complex128, fftSize)
	for i := range n {
		for k := range fftSize {
			buf[k] = complex(float64(x[i*hop+k])*window[k], 0)
		}
		fft(buf)
		row := make([]float32, bins)
		for f := range bins {
			row[f] = float32(math.Log(cmplx.Abs(buf[binLo+f]) + 1e-6))
		}
		out[i] = row
	}
	return out
}

// fft はその場で計算する基数 2 の FFT
func fft(a []complex128) {
	n := len(a)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			a[i], a[j] = a[j], a[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		w := cmplx.Exp(complex(0, -2*math.Pi/float64(size)))
		for start := 0; start < n; start += size {
			wk := complex(1, 0)
			for k := range size / 2 {
				u, v := a[start+k], a[start+k+size/2]*wk
				a[start+k], a[start+k+size/2] = u+v, u-v
				wk *= w
			}
		}
	}
}

type peak struct {
	t, f int
	v    float32
}

// peaks は近所でいちばん大きく、そのコマの中央値より十分大きいところ。1 秒あたり peaksPerSec 個まで（大きい順）
func peaks(s [][]float32) []peak {
	n := len(s)
	if n == 0 {
		return nil
	}
	// 近所の最大（周波数の向き、時刻の向きの順に。外は -inf）
	rowMax := make([][]float32, n)
	for t := range n {
		rowMax[t] = slidingMax(s[t], peakF)
	}
	colMax := make([][]float32, n)
	for t := range colMax {
		colMax[t] = make([]float32, bins)
	}
	col := make([]float32, n)
	for f := range bins {
		for t := range n {
			col[t] = rowMax[t][f]
		}
		m := slidingMax(col, peakT)
		for t := range n {
			colMax[t][f] = m[t]
		}
	}
	var out []peak
	sorted := make([]float32, bins)
	for t := range n {
		copy(sorted, s[t])
		slices.Sort(sorted)
		// numpy.median（偶数個なら真ん中の 2 つの平均）
		median := (sorted[bins/2-1] + sorted[bins/2]) / 2
		for f := range bins {
			v := s[t][f]
			if v == colMax[t][f] && v > median+peakAbove && v > peakMin {
				out = append(out, peak{t, f, v})
			}
		}
	}
	// 1 秒ごとに大きい順に並べて、上限まで残す
	sec := func(p peak) int { return int(float64(p.t) / FramesPerSecond) }
	slices.SortStableFunc(out, func(a, b peak) int {
		if c := cmp.Compare(sec(a), sec(b)); c != 0 {
			return c
		}
		return cmp.Compare(b.v, a.v)
	})
	var kept []peak
	for i := 0; i < len(out); {
		j := i
		for j < len(out) && sec(out[j]) == sec(out[i]) {
			j++
		}
		kept = append(kept, out[i:min(j, i+peaksPerSec)]...)
		i = j
	}
	slices.SortFunc(kept, func(a, b peak) int {
		if c := cmp.Compare(a.t, b.t); c != 0 {
			return c
		}
		return cmp.Compare(a.f, b.f)
	})
	return kept
}

// slidingMax は幅 w（奇数）の窓の最大。窓が外にはみ出すところは、はみ出した分を見ない
func slidingMax(x []float32, w int) []float32 {
	half := w / 2
	out := make([]float32, len(x))
	for i := range x {
		m := float32(math.Inf(-1))
		for k := max(0, i-half); k <= min(len(x)-1, i+half); k++ {
			m = max(m, x[k])
		}
		out[i] = m
	}
	return out
}

// hashes は山を後ろの山と組にしたハッシュ（f1 8bit, f2 8bit, dt 6bit）。同じ時刻の山から fanout 個まで
func hashes(p []peak) []Hash {
	type pair struct {
		j, i int
		h    uint32
	}
	var out []Hash
	var group []pair
	for i := 0; i < len(p); {
		// 同じ時刻の山をまとめて、近い相手から順に組にする
		end := i
		for end < len(p) && p[end].t == p[i].t {
			end++
		}
		group = group[:0]
		for a := i; a < end; a++ {
			for j := 1; j <= pairLookhead && a+j < len(p); j++ {
				b := p[a+j]
				dt, df := b.t-p[a].t, b.f-p[a].f
				if dt >= dtMin && dt <= dtMax && df >= -dfMax && df <= dfMax {
					group = append(group, pair{j, a, uint32(p[a].f)<<14 | uint32(b.f)<<6 | uint32(dt)})
				}
			}
		}
		slices.SortStableFunc(group, func(x, y pair) int {
			if c := cmp.Compare(x.j, y.j); c != 0 {
				return c
			}
			return cmp.Compare(x.i, y.i)
		})
		for _, g := range group[:min(len(group), fanout)] {
			out = append(out, Hash{g.h, int32(p[i].t)})
		}
		i = end
	}
	return out
}
