package cmprint

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// TestStream は、届いた分から作る指紋が、全体を FromPCM にした指紋と同じになることを確かめる
func TestStream(t *testing.T) {
	all := pcm(synth(11, 23.4), 0.8, 0.01, 5)
	var s Stream
	var got []Hash
	r := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < len(all); {
		n := min(len(all)-i, 1+r.IntN(3000))
		got = append(got, s.Write(all[i:i+n])...)
		i += n
	}
	if s.Seconds() != 22 {
		t.Errorf("指紋にし終えた秒: %d、22 のはず", s.Seconds())
	}
	var want []Hash
	dropped := 0
	for _, h := range FromPCM(all) {
		if h.T >= secondFrame(s.Seconds()) {
			continue
		}
		if !streamable(h.T) {
			dropped++
			continue
		}
		want = append(want, h)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("指紋が全体のものと違う: %d 個、%d 個のはず", len(got), len(want))
	}
	if len(want) < 2000 || dropped > len(want)/50 {
		t.Errorf("作らない組が多すぎる: %d 個のうち %d 個", len(want)+dropped, dropped)
	}
	if len(s.pcm) > 4*SampleRate+streamTail {
		t.Errorf("音を %d サンプル覚えている", len(s.pcm))
	}
}

// BenchmarkStream は 1 秒分の音を足して指紋にする手間（ライブ 1 本あたり 1 秒ごと）
func BenchmarkStream(b *testing.B) {
	all := pcm(synth(11, 60), 0.8, 0.01, 5)
	var s Stream
	s.Write(all[:10*SampleRate])
	i := 10
	b.ResetTimer()
	for b.Loop() {
		if i+1 > 60 {
			b.StopTimer()
			s, i = Stream{}, 10
			s.Write(all[:10*SampleRate])
			b.StartTimer()
		}
		s.Write(all[i*SampleRate : (i+1)*SampleRate])
		i++
	}
}
