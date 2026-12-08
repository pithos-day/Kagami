package store

import "strconv"

// SwapRules は 2 つのルールの中身を入れ替えたときに、ルール ID に付けた作成者とフォルダの指定も入れ替える。
// past はこれまでの録画（ルール ID は前の中身のまま残る）で、フォルダが決まっていないものは
// 手でフォルダから出したものと同じ扱いにして、入れ替えたあとのルールの指定で入れないようにする
func (s *Store) SwapRules(a, b int64, past []int64) error {
	ka, kb := strconv.FormatInt(a, 10), strconv.FormatInt(b, 10)
	s.mu.Lock()
	defer s.mu.Unlock()
	swapKeys(s.d.RuleOwners, ka, kb)
	swapKeys(s.d.RuleFolders, ka, kb)
	for _, id := range past {
		if _, ok := s.d.RecordedFolders[recKey(id)]; !ok {
			s.d.RecordedFolders[recKey(id)] = ""
		}
	}
	return s.saveLocked()
}

func swapKeys[V any](m map[string]V, a, b string) {
	va, okA := m[a]
	vb, okB := m[b]
	delete(m, a)
	delete(m, b)
	if okA {
		m[b] = va
	}
	if okB {
		m[a] = vb
	}
}
