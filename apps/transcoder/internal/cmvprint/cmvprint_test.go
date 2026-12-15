package cmvprint

import (
	"math/rand/v2"
	"reflect"
	"testing"
)

// noise は seed で決まる、絵柄のあるコマ（なめらかな模様に細かいざらつきを足したもの）
func noise(seed uint64) []byte {
	r := rand.New(rand.NewPCG(seed, 1))
	img := make([]byte, FrameBytes)
	// 4x4 のブロックごとの明るさ（低い周波数に絵柄が出る）
	var blocks [8][8]float64
	for y := range 8 {
		for x := range 8 {
			blocks[y][x] = 30 + r.Float64()*190
		}
	}
	for y := range Size {
		for x := range Size {
			img[y*Size+x] = byte(blocks[y/4][x/4] + r.Float64()*20)
		}
	}
	return img
}

func TestFromGray(t *testing.T) {
	a, ok := FromGray(noise(1))
	if !ok {
		t.Fatal("絵柄のあるコマを指紋にしない")
	}
	// 画質が落ちたコマ（明るさが変わり、ざらつきが増えた）は近い
	worse := noise(1)
	r := rand.New(rand.NewPCG(9, 9))
	for i, v := range worse {
		worse[i] = byte(min(255, float64(v)*0.9+10+r.Float64()*12))
	}
	b, _ := FromGray(worse)
	if d := Distance(a, b); d > MaxDistance {
		t.Errorf("画質が落ちた同じコマ: 違い %d", d)
	}
	// 違うコマは遠い
	for seed := uint64(2); seed < 30; seed++ {
		c, _ := FromGray(noise(seed))
		if d := Distance(a, c); d <= 3*MaxDistance {
			t.Errorf("違うコマ %d: 違い %d", seed, d)
		}
	}
	// 絵柄のないコマ（真っ黒・ほぼ一色）は指紋にしない
	flat := make([]byte, FrameBytes)
	for i := range flat {
		flat[i] = byte(16 + i%3)
	}
	if _, ok := FromGray(flat); ok {
		t.Error("絵柄のないコマを指紋にした")
	}
}

func hashOf(seed uint64) Hash {
	h, _ := FromGray(noise(seed))
	return h
}

func TestIndexMatch(t *testing.T) {
	var x Index
	// CM 1: 0〜900ms は止まった絵（seed 100）、そのあと 100ms ごとに違う絵
	var cm1 []Frame
	for ms := int32(0); ms < 900; ms += 33 {
		cm1 = append(cm1, Frame{Hash: hashOf(100), Ms: ms})
	}
	for i := range 20 {
		cm1 = append(cm1, Frame{Hash: hashOf(200 + uint64(i)), Ms: 900 + int32(i)*100})
	}
	x.Add(1, cm1)
	x.Add(2, []Frame{{Hash: hashOf(300), Ms: 0}, {Hash: hashOf(301), Ms: 100}})

	// 動いている絵の 1 コマで、始まりまで分かる
	got := x.Match([]Query{{Hash: hashOf(205), At: 10_000}}, 0)
	if len(got) != 1 || got[0].ID != 1 || got[0].Start != 10_000-1400 || got[0].Frames != 1 {
		t.Errorf("1 コマ: %+v", got)
	}
	// 止まった絵の最初のコマなら、CM の始まりの候補のうち早い方
	got = x.Match([]Query{{Hash: hashOf(100), At: 5_000}}, 0)
	if len(got) != 1 || got[0].ID != 1 || got[0].Start > 5_000-400 {
		t.Errorf("止まった絵: %+v", got)
	}
	// 止まった絵のあとに動いた絵が来れば、そろった始まりに決まる
	got = x.Match([]Query{{Hash: hashOf(100), At: 5_000}, {Hash: hashOf(100), At: 5_300}, {Hash: hashOf(201), At: 6_000}, {Hash: hashOf(202), At: 6_100}}, 0)
	if len(got) == 0 || got[0].ID != 1 || got[0].Start != 5_000 || got[0].First != 5_000 || got[0].Last != 6_100 {
		t.Errorf("止まった絵のあと: %+v", got)
	}
	// 知らない絵は見つからない
	if got := x.Match([]Query{{Hash: hashOf(999), At: 0}}, 0); len(got) != 0 {
		t.Errorf("知らない絵: %+v", got)
	}
	// from より前に足したコマとは照らし合わせない（続きから照らし合わせる）
	if got := x.Match([]Query{{Hash: hashOf(205), At: 0}}, len(cm1)); len(got) != 0 {
		t.Errorf("照らし合わせ済みのコマ: %+v", got)
	}
	if got := x.Match([]Query{{Hash: hashOf(301), At: 1_000}}, len(cm1)); len(got) != 1 || got[0].ID != 2 || got[0].Start != 900 {
		t.Errorf("続きのコマ: %+v", got)
	}
}

// TestBlocks は、区切りが 256 ビットを重ならずに覆うことを確かめる（どのビットを変えても、変わる区切りは 1 つだけ）
func TestBlocks(t *testing.T) {
	var zero Hash
	for bit := range 256 {
		var h Hash
		h[bit/64] = 1 << (bit % 64)
		changed := 0
		for b := range blocks {
			if blockValue(h, b) != blockValue(zero, b) {
				changed++
			}
		}
		if changed != 1 {
			t.Fatalf("ビット %d で変わる区切り: %d", bit, changed)
		}
	}
}

// TestIndexTable は、区切りの表で引いても、総当たりと同じ結果になることを確かめる
// （違いが MaxDistance ちょうどのコマも見落とさない。表を作ったあとに足したコマも見る）
func TestIndexTable(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	random := func() Hash { return Hash{r.Uint64(), r.Uint64(), r.Uint64(), r.Uint64()} }
	flip := func(h Hash, n int) Hash {
		for _, bit := range r.Perm(256)[:n] {
			h[bit/64] ^= 1 << (bit % 64)
		}
		return h
	}
	var x Index
	var all []Hash
	for id := range 60 {
		fs := make([]Frame, 500)
		for i := range fs {
			h := random()
			if i > 0 && i%3 != 0 {
				h = flip(fs[i-1].Hash, r.IntN(6)) // 続くコマは似ている
			}
			fs[i] = Frame{Hash: h, Ms: int32(i * 33)}
			all = append(all, h)
		}
		x.Add(uint32(id), fs)
	}
	if x.table == nil || x.table.n == len(all) {
		t.Fatalf("表に入れていないコマも残るはず: %+v", x.table != nil)
	}
	var qs []Query
	for i := range 400 {
		h := random()
		if i%4 != 0 {
			h = flip(all[r.IntN(len(all))], r.IntN(MaxDistance+6))
		}
		qs = append(qs, Query{Hash: h, At: int64(10_000 + i*100)})
	}
	brute := x
	brute.table = nil
	for _, from := range []int{0, 7_000, x.table.n - 1, x.table.n + 10, len(all)} {
		for k := 0; k < len(qs); k += 5 {
			got, want := x.Match(qs[k:k+5], from), brute.Match(qs[k:k+5], from)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("from %d, Query %d〜: 表 %+v、総当たり %+v", from, k, got, want)
			}
		}
	}
}

func BenchmarkIndexMatch(b *testing.B) {
	r := rand.New(rand.NewPCG(1, 2))
	var x Index
	for id := range 769 {
		fs := make([]Frame, 580)
		for i := range fs {
			fs[i] = Frame{Hash: Hash{r.Uint64(), r.Uint64(), r.Uint64(), r.Uint64()}, Ms: int32(i * 33)}
		}
		x.Add(uint32(id), fs)
	}
	qs := make([]Query, 5)
	for i := range qs {
		qs[i] = Query{Hash: Hash{r.Uint64(), r.Uint64(), r.Uint64(), r.Uint64()}, At: int64(i * 100)}
	}
	for b.Loop() {
		x.Match(qs, 0)
	}
}
