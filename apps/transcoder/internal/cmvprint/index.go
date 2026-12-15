package cmvprint

import (
	"slices"
	"sort"

	"github.com/pithos-day/kagami/apps/transcoder/internal/xmath"
)

const (
	// MaxDistance は同じコマとみなす指紋の違い（256 ビット中）。
	// 実際の録画で、同じ CM の別の放送は 0〜8、本編や違う CM はいちばん近くても 48 以上だった
	MaxDistance = 20
	// 始まりの時刻をまとめる幅（ミリ秒）
	startBin = 500
	// 指紋を MaxDistance+1 個に区切ると、違いが MaxDistance 以下の 2 つの指紋は、どれか 1 つの区切りが必ず同じになる（鳩の巣原理）。
	// 区切りの値で引く表を作り、同じ区切りを持つコマだけと比べる（総当たりと同じ結果になる）
	blocks = MaxDistance + 1
	// 表に入れていないコマ（あとから足したもの）がこれと、表のコマの数の 1/8 を超えたら、表を作り直す
	minUnindexed = 8192
)

// blockLo・blockBits は区切りの始まりのビットと長さ（256 ビットを 13 ビット 4 つと 12 ビット 17 に分ける）
var blockLo, blockBits = func() (lo, bits [blocks]int) {
	pos := 0
	for b := range blocks {
		bits[b] = 256 / blocks
		if b < 256%blocks {
			bits[b]++
		}
		lo[b] = pos
		pos += bits[b]
	}
	return lo, bits
}()

// blockValue は h の b 番目の区切りの値
func blockValue(h Hash, b int) uint32 {
	lo, n := blockLo[b], blockBits[b]
	w, off := lo/64, lo%64
	v := h[w] >> off
	if off+n > 64 {
		v |= h[w+1] << (64 - off)
	}
	return uint32(v & (1<<n - 1))
}

// table は先頭 n 個のコマを、区切りの値で引けるようにしたもの。作ったあとは変えない（Index のコピーどうしで共有する）
type table struct {
	n int
	// idx[b][start[b][v]:start[b][v+1]] は、b 番目の区切りの値が v のコマの番号
	start [blocks][]int32
	idx   [blocks][]int32
}

func newTable(hashes []Hash) *table {
	t := &table{n: len(hashes)}
	for b := range blocks {
		start := make([]int32, 1<<blockBits[b]+1)
		for _, h := range hashes {
			start[blockValue(h, b)+1]++
		}
		for v := 1; v < len(start); v++ {
			start[v] += start[v-1]
		}
		idx := make([]int32, len(hashes))
		next := slices.Clone(start)
		for i, h := range hashes {
			v := blockValue(h, b)
			idx[next[v]] = int32(i)
			next[v]++
		}
		t.start[b], t.idx[b] = start, idx
	}
	return t
}

// Frame は集めた CM の 1 コマ。Ms は CM の始まりからのミリ秒
type Frame struct {
	Hash Hash
	Ms   int32
}

// Index は集めた CM のコマ。CM を足すだけで除かない（足した順に並ぶので、途中まで照らし合わせた続きから照らし合わせられる）。
// 値をコピーしたものは、コピーした時点までのコマを持ち、元に CM を足しても変わらない
type Index struct {
	ids    []uint32
	ms     []int32
	hashes []Hash
	// table は先頭 table.n 個のコマを引く表。それより後のコマは総当たりで比べる
	table *table
}

// Add は CM（id）のコマを足す。id は呼び出す側が決める
func (x *Index) Add(id uint32, fs []Frame) {
	for _, f := range fs {
		x.ids = append(x.ids, id)
		x.ms = append(x.ms, f.Ms)
		x.hashes = append(x.hashes, f.Hash)
	}
	indexed := 0
	if x.table != nil {
		indexed = x.table.n
	}
	if n := len(x.ids) - indexed; n > minUnindexed && n > indexed/8 {
		x.table = newTable(x.hashes)
	}
}

// near は from 番目より後に足したコマのうち、h との違いが MaxDistance 以下のものを、番号と違いで fn に渡す
func (x Index) near(h Hash, from int, fn func(i, d int)) {
	indexed := 0
	if t := x.table; t != nil {
		indexed = t.n
		var qv [blocks]uint32
		for b := range blocks {
			qv[b] = blockValue(h, b)
		}
		for b := range blocks {
			for _, i := range t.idx[b][t.start[b][qv[b]]:t.start[b][qv[b]+1]] {
				if int(i) < from {
					continue
				}
				d := Distance(h, x.hashes[i])
				// 前の区切りも同じなら、そこで渡した
				if d > MaxDistance {
					continue
				}
				if sameBlockBefore(x.hashes[i], &qv, b) {
					continue
				}
				fn(int(i), d)
			}
		}
	}
	for i := max(from, indexed); i < len(x.ids); i++ {
		if d := Distance(h, x.hashes[i]); d <= MaxDistance {
			fn(i, d)
		}
	}
}

// sameBlockBefore は h の b より前の区切りに、qv と同じ値のものがあるか
func sameBlockBefore(h Hash, qv *[blocks]uint32, b int) bool {
	for p := range b {
		if blockValue(h, p) == qv[p] {
			return true
		}
	}
	return false
}

// Len は足したコマの数
func (x Index) Len() int { return len(x.ids) }

// Query はライブの 1 コマ。At は放送時刻（Unix ミリ秒）
type Query struct {
	Hash Hash
	At   int64
}

// Match は見つかった CM。Start は CM が始まった放送時刻、First・Last は一致したコマの最初と最後の放送時刻、
// Frames は一致したコマの数（ミリ秒は Unix ミリ秒）
type Match struct {
	ID          uint32
	Start       int64
	First, Last int64
	Frames      int
}

// Match は qs のコマと、from 番目より後に足したコマを照らし合わせる。
// 止まった絵のように 1 つの CM の中で同じコマが続くと、始まりの候補がいくつも出るので、始まりを startBin ごとにまとめて、
// 一致したコマの多いものを選ぶ（同じ数なら早い方）。同じ CM の隣の幅は 1 つにまとめる
func (x Index) Match(qs []Query, from int) []Match {
	type key struct {
		id  uint32
		bin int64
	}
	type acc struct {
		frames      int
		first, last int64
		start       int64
		// best は start を決めたコマの違い。同じ違いなら、前の Query の、前に足したコマに決める（bestQ・bestI）
		best, bestQ, bestI int
	}
	votes := map[key]*acc{}
	seen := map[key]bool{}
	for qi, q := range qs {
		clear(seen)
		x.near(q.Hash, from, func(i, d int) {
			start := q.At - int64(x.ms[i])
			k := key{x.ids[i], xmath.FloorDiv(start, startBin)}
			a := votes[k]
			if a == nil {
				a = &acc{first: q.At, last: q.At, start: start, best: d, bestQ: qi, bestI: i}
				votes[k] = a
			}
			if d < a.best || (d == a.best && qi == a.bestQ && i < a.bestI) {
				a.start, a.best, a.bestQ, a.bestI = start, d, qi, i
			}
			// 1 つのコマは、同じ始まりに 1 票だけ入れる
			if !seen[k] {
				seen[k] = true
				a.frames++
				a.first, a.last = min(a.first, q.At), max(a.last, q.At)
			}
		})
	}
	var out []Match
	for k, a := range votes {
		frames, first, last := a.frames, a.first, a.last
		skip := false
		for _, d := range []int64{-1, 1} {
			n := votes[key{k.id, k.bin + d}]
			if n == nil {
				continue
			}
			if n.frames > a.frames || (n.frames == a.frames && d < 0) {
				skip = true
			}
			frames += n.frames
			first, last = min(first, n.first), max(last, n.last)
		}
		if skip {
			continue
		}
		out = append(out, Match{ID: k.id, Start: a.start, First: first, Last: last, Frames: frames})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Frames != out[j].Frames {
			return out[i].Frames > out[j].Frames
		}
		if out[i].ID != out[j].ID {
			return out[i].ID < out[j].ID
		}
		return out[i].Start < out[j].Start
	})
	return out
}
