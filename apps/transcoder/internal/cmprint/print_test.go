package cmprint

import (
	"math"
	"math/rand/v2"
	"reflect"
	"testing"
)

// synth は seed から決まる、音の高さが 0.1 秒ごとに変わる和音（CM の代わり）。seconds 秒
func synth(seed uint64, seconds float64) []float64 {
	r := rand.New(rand.NewPCG(seed, seed))
	n := int(seconds * SampleRate)
	out := make([]float64, n)
	step := SampleRate / 10
	for s := 0; s < n; s += step {
		var freqs []float64
		for range 3 {
			freqs = append(freqs, 300+r.Float64()*3200)
		}
		for i := s; i < min(n, s+step); i++ {
			t := float64(i) / SampleRate
			for _, f := range freqs {
				out[i] += 0.1 * math.Sin(2*math.Pi*f*t)
			}
		}
	}
	return out
}

// pcm は音量 gain に雑音を足した 16bit
func pcm(x []float64, gain, noise float64, seed uint64) []int16 {
	r := rand.New(rand.NewPCG(seed, 1))
	out := make([]int16, len(x))
	for i, v := range x {
		out[i] = int16(max(-32768, min(32767, (v*gain+r.NormFloat64()*noise)*32767)))
	}
	return out
}

func TestMatch(t *testing.T) {
	// CM 2 本の指紋を集めておく
	idx := NewIndex()
	cmA, cmB := synth(1, 15), synth(2, 15)
	idx.Add(1, FromPCM(pcm(cmA, 1, 0, 1)))
	idx.Add(2, FromPCM(pcm(cmB, 1, 0, 2)))

	// 本編 20.3 秒のあとに CM B が流れる。音量を下げ、雑音を足す
	stream := append(synth(3, 20.3), cmB...)
	stream = append(stream, synth(4, 10)...)
	query := FromPCM(pcm(stream, 0.5, 0.01, 9))
	got := idx.Match(query, MinVotes)
	if len(got) == 0 || got[0].ID != 2 {
		t.Fatalf("CM B が見つからない: %+v", got)
	}
	if at := float64(got[0].Offset) / FramesPerSecond; math.Abs(at-20.3) > 0.1 {
		t.Errorf("CM B の始まりが %.2f 秒、20.3 秒のはず", at)
	}
	for _, m := range got {
		if m.ID == 1 {
			t.Errorf("流れていない CM A が見つかった: %+v", m)
		}
	}

	// 流れ始めの 2 秒だけでも見つかる
	head := FromPCM(pcm(stream[:int(22.3*SampleRate)], 0.5, 0.01, 9))
	if got := idx.Match(head, MinVotes); len(got) == 0 || got[0].ID != 2 {
		t.Errorf("流れ始めの 2 秒で CM B が見つからない: %+v", got)
	}

	// CM のない音では見つからない
	if got := idx.Match(FromPCM(pcm(synth(5, 60), 1, 0.01, 3)), MinVotes); len(got) > 0 {
		t.Errorf("CM のない音で見つかった: %+v", got)
	}

	// 除いた CM は見つからない
	idx.Remove(2, FromPCM(pcm(cmB, 1, 0, 2)))
	if got := idx.Match(query, MinVotes); len(got) > 0 {
		t.Errorf("除いた CM が見つかった: %+v", got)
	}
	if len(idx.byHash) == 0 {
		t.Error("CM A の指紋まで消えた")
	}
}

func TestFFT(t *testing.T) {
	// 1 つの周波数の音は、その周波数のところだけが大きい
	a := make([]complex128, fftSize)
	for i := range a {
		a[i] = complex(math.Cos(2*math.Pi*10*float64(i)/fftSize), 0)
	}
	fft(a)
	for k := range fftSize / 2 {
		mag := math.Hypot(real(a[k]), imag(a[k]))
		if k == 10 && math.Abs(mag-fftSize/2) > 1e-6 || k != 10 && mag > 1e-6 {
			t.Errorf("%d: %.3f", k, mag)
		}
	}
}

// TestTally は、指紋を分けて数え足した票が、まとめて照らし合わせたもの（Match）と同じになることを確かめる
func TestTally(t *testing.T) {
	idx := NewIndex()
	for i := range 5 {
		idx.Add(uint32(i), FromPCM(pcm(synth(uint64(20+i), 15), 1, 0, 1)))
	}
	var stream []float64
	for i := range 5 {
		stream = append(stream, synth(uint64(40+i), 3.3)...)
		stream = append(stream, synth(uint64(20+i), 15)...)
	}
	query := FromPCM(pcm(stream, 0.5, 0.01, 9))
	want := idx.Match(query, MinVotes)
	if len(want) < 5 {
		t.Fatalf("CM が見つからない: %+v", want)
	}
	tally := NewTally(MinVotes)
	for i := 0; i < len(query); i += 97 {
		idx.Count(tally, query[i:min(len(query), i+97)])
	}
	if got := tally.Matches(); !reflect.DeepEqual(got, want) {
		t.Errorf("数え足した票: %+v、%+v のはず", got, want)
	}
}
