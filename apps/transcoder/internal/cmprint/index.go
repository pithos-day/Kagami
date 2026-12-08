package cmprint

import (
	"sort"
)

const (
	// MinVotes は一致とみなす、時刻のずれがそろったハッシュの数（実際の録画で、違う CM どうしではまず届かない）
	MinVotes = 20
	// 時刻のずれをまとめる幅（コマ）
	offsetBin = 3
)

type entry struct {
	id uint32
	t  int32
}

// Index は CM ごとの指紋を引けるようにしたもの。id は呼び出す側が決める
type Index struct {
	byHash map[uint32][]entry
}

func NewIndex() *Index { return &Index{byHash: map[uint32][]entry{}} }

// Add は CM（id）の指紋を足す。時刻は CM の始まりからのコマ
func (x *Index) Add(id uint32, hs []Hash) {
	for _, h := range hs {
		x.byHash[h.Hash] = append(x.byHash[h.Hash], entry{id, h.T})
	}
}

// Remove は CM（id）の指紋を除く
func (x *Index) Remove(id uint32, hs []Hash) {
	for _, h := range hs {
		es := x.byHash[h.Hash]
		for i := 0; i < len(es); i++ {
			if es[i].id == id && es[i].t == h.T {
				es = append(es[:i], es[i+1:]...)
				i--
			}
		}
		if len(es) == 0 {
			delete(x.byHash, h.Hash)
		} else {
			x.byHash[h.Hash] = es
		}
	}
}

// Match は query の中で見つかった CM。Offset は query の時刻（コマ）で CM が始まる位置、Votes はそろったハッシュの数
type Match struct {
	ID     uint32
	Offset int32
	Votes  int
	// First・Last は一致したハッシュの query での最初と最後の時刻（コマ）
	First, Last int32
}

func floorDiv(a, b int32) int32 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

// Match は query の指紋と時刻のずれがそろったハッシュが minVotes 以上の CM を、票の多い順に返す。
// 同じ CM の近いずれ（隣のまとまり）は 1 つにまとめる
func (x *Index) Match(query []Hash, minVotes int) []Match {
	type key struct {
		id  uint32
		bin int32
	}
	type acc struct {
		votes       int
		first, last int32
	}
	votes := map[key]*acc{}
	for _, q := range query {
		for _, e := range x.byHash[q.Hash] {
			k := key{e.id, floorDiv(q.T-e.t, offsetBin)}
			a := votes[k]
			if a == nil {
				a = &acc{first: q.T, last: q.T}
				votes[k] = a
			}
			a.votes++
			a.first, a.last = min(a.first, q.T), max(a.last, q.T)
		}
	}
	var out []Match
	for k, a := range votes {
		// 隣のまとまりと合わせて数える（ずれがまとまりの境目にかかったとき）。自分より多い隣があれば、そちらに任せる
		total := a.votes
		skip := false
		for _, d := range []int32{-1, 1} {
			if n := votes[key{k.id, k.bin + d}]; n != nil {
				if n.votes > a.votes || (n.votes == a.votes && d < 0) {
					skip = true
				}
				total += n.votes
			}
		}
		if skip || total < minVotes {
			continue
		}
		out = append(out, Match{ID: k.id, Offset: k.bin * offsetBin, Votes: total, First: a.first, Last: a.last})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Votes != out[j].Votes {
			return out[i].Votes > out[j].Votes
		}
		if out[i].ID != out[j].ID {
			return out[i].ID < out[j].ID
		}
		return out[i].Offset < out[j].Offset
	})
	return out
}
