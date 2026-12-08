package store

import "strconv"

// MoveRules はルールの中身を別の ID へ移したときに、ルール ID に付けた作成者とフォルダの指定も移す。
// moves は前の ID → 中身を移した先の ID（入れ替えや回転なので、行き先も moves のキーに入っている）。
// past はこれまでの録画（ルール ID は前の中身のまま残る）で、フォルダが決まっていないものは
// 手でフォルダから出したものと同じ扱いにして、移したあとのルールの指定で入れないようにする
func (s *Store) MoveRules(moves map[int64]int64, past []int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	moveKeys(s.d.RuleOwners, moves)
	moveKeys(s.d.RuleFolders, moves)
	for _, id := range past {
		if _, ok := s.d.RecordedFolders[recKey(id)]; !ok {
			s.d.RecordedFolders[recKey(id)] = ""
		}
	}
	return s.saveLocked()
}

func moveKeys[V any](m map[string]V, moves map[int64]int64) {
	old := make(map[string]V, len(moves))
	for from := range moves {
		k := strconv.FormatInt(from, 10)
		if v, ok := m[k]; ok {
			old[k] = v
		}
		delete(m, k)
	}
	for from, to := range moves {
		if v, ok := old[strconv.FormatInt(from, 10)]; ok {
			m[strconv.FormatInt(to, 10)] = v
		}
	}
}
