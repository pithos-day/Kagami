package cmvprint

import "sort"

const (
	// MaxDistance は同じコマとみなす指紋の違い（256 ビット中）。
	// 実際の録画で、同じ CM の別の放送は 0〜8、本編や違う CM はいちばん近くても 48 以上だった
	MaxDistance = 20
	// 始まりの時刻をまとめる幅（ミリ秒）
	startBin = 500
)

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
}

// Add は CM（id）のコマを足す。id は呼び出す側が決める
func (x *Index) Add(id uint32, fs []Frame) {
	for _, f := range fs {
		x.ids = append(x.ids, id)
		x.ms = append(x.ms, f.Ms)
		x.hashes = append(x.hashes, f.Hash)
	}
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

func floorDiv(a, b int64) int64 {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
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
		best        int
	}
	votes := map[key]*acc{}
	seen := map[key]bool{}
	for _, q := range qs {
		clear(seen)
		for i := from; i < len(x.ids); i++ {
			d := Distance(q.Hash, x.hashes[i])
			if d > MaxDistance {
				continue
			}
			start := q.At - int64(x.ms[i])
			k := key{x.ids[i], floorDiv(start, startBin)}
			a := votes[k]
			if a == nil {
				a = &acc{first: q.At, last: q.At, start: start, best: d}
				votes[k] = a
			}
			if d < a.best {
				a.start, a.best = start, d
			}
			// 1 つのコマは、同じ始まりに 1 票だけ入れる
			if !seen[k] {
				seen[k] = true
				a.frames++
				a.first, a.last = min(a.first, q.At), max(a.last, q.At)
			}
		}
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
