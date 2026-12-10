package store

import (
	"errors"
	"math"
	"slices"
	"strconv"
)

var ErrInvalidPosition = errors.New("再生位置が正しくありません")

func recKey(id int64) string { return strconv.FormatInt(id, 10) }

// SetRecordedOwner は録画を予約したユーザーを記録する。すでに決まっていれば変えない
func (s *Store) SetRecordedOwner(recordedID int64, userID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := recKey(recordedID)
	if _, ok := s.d.RecordedOwners[key]; ok {
		return nil
	}
	s.d.RecordedOwners[key] = userID
	return s.saveLocked()
}

// HasRecordedOwner は録画を予約したユーザーが決まっていれば true
func (s *Store) HasRecordedOwner(recordedID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.d.RecordedOwners[recKey(recordedID)]
	return ok
}

func (s *Store) setFavoriteUsersLocked(key string, users []string) {
	if len(users) == 0 {
		delete(s.d.Favorites, key)
		return
	}
	s.d.Favorites[key] = users
}

// SetFavorite は録画をお気に入りにする（on が false なら外す）
func (s *Store) SetFavorite(recordedID int64, userID string, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := recKey(recordedID)
	users := s.d.Favorites[key]
	has := slices.Contains(users, userID)
	switch {
	case on && !has:
		users = append(users, userID)
	case !on && has:
		users = slices.DeleteFunc(users, func(u string) bool { return u == userID })
	default:
		return nil
	}
	s.setFavoriteUsersLocked(key, users)
	return s.saveLocked()
}

// SetProgress は録画をどこまで見たかを記録する
func (s *Store) SetProgress(userID string, recordedID int64, position float64) error {
	if math.IsNaN(position) || math.IsInf(position, 0) || position < 0 {
		return ErrInvalidPosition
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.d.Progress[userID]
	if m == nil {
		m = map[string]float64{}
		s.d.Progress[userID] = m
	}
	m[recKey(recordedID)] = math.Round(position*10) / 10
	return s.saveLocked()
}

// Progress は userID が録画をどこまで見たか（秒）。記録がなければ 0
func (s *Store) Progress(userID string, recordedID int64) float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.Progress[userID][recKey(recordedID)]
}

// RecordedMeta は録画ごとの、予約した人・お気に入りの数と、見ている人のお気に入り・視聴位置
type RecordedMeta struct {
	// 録画 ID → 予約したユーザーの ID（削除されたユーザーは空文字）
	Owners map[string]string `json:"owners"`
	// 録画 ID → お気に入りにした人の数
	Favorites map[string]int `json:"favorites"`
	// 見ている人がお気に入りにした録画 ID
	MyFavorites []string `json:"myFavorites"`
	// 録画 ID → 見ている人がどこまで見たか（秒）
	Progress map[string]float64 `json:"progress"`
	// 録画 ID → 保存用の mp4 にエンコードした記録
	Archives map[string]Archive `json:"archives"`
}

func (s *Store) RecordedMeta(userID string) RecordedMeta {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := RecordedMeta{
		Owners:      make(map[string]string, len(s.d.RecordedOwners)),
		Favorites:   make(map[string]int, len(s.d.Favorites)),
		MyFavorites: []string{},
		Progress:    map[string]float64{},
		Archives:    make(map[string]Archive, len(s.d.Archives)),
	}
	for id, a := range s.d.Archives {
		m.Archives[id] = a
	}
	for id, owner := range s.d.RecordedOwners {
		if s.findLocked(owner) == nil {
			owner = ""
		}
		m.Owners[id] = owner
	}
	for id, users := range s.d.Favorites {
		m.Favorites[id] = len(users)
		if slices.Contains(users, userID) {
			m.MyFavorites = append(m.MyFavorites, id)
		}
	}
	slices.Sort(m.MyFavorites)
	for id, pos := range s.d.Progress[userID] {
		m.Progress[id] = pos
	}
	return m
}

// ForgetRecorded は消えた録画の記録（予約した人・お気に入り・視聴位置・エンコード・ゴミ箱・フォルダ）を消す
func (s *Store) ForgetRecorded(recordedIDs ...int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, id := range recordedIDs {
		key := recKey(id)
		if _, ok := s.d.RecordedOwners[key]; ok {
			delete(s.d.RecordedOwners, key)
			changed = true
		}
		if _, ok := s.d.Favorites[key]; ok {
			delete(s.d.Favorites, key)
			changed = true
		}
		for _, m := range s.d.Progress {
			if _, ok := m[key]; ok {
				delete(m, key)
				changed = true
			}
		}
		if _, ok := s.d.Archives[key]; ok {
			delete(s.d.Archives, key)
			changed = true
		}
		if _, ok := s.d.Trash[key]; ok {
			delete(s.d.Trash, key)
			changed = true
		}
		if _, ok := s.d.RecordedFolders[key]; ok {
			delete(s.d.RecordedFolders, key)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return s.saveLocked()
}

// KnownRecorded は記録のある録画 ID（消えた録画の片付けに使う）
func (s *Store) KnownRecorded() []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	for id := range s.d.RecordedOwners {
		seen[id] = true
	}
	for id := range s.d.Favorites {
		seen[id] = true
	}
	for _, m := range s.d.Progress {
		for id := range m {
			seen[id] = true
		}
	}
	for id := range s.d.Archives {
		seen[id] = true
	}
	for id := range s.d.Trash {
		seen[id] = true
	}
	for id := range s.d.RecordedFolders {
		seen[id] = true
	}
	ids := make([]int64, 0, len(seen))
	for id := range seen {
		if n, err := strconv.ParseInt(id, 10, 64); err == nil {
			ids = append(ids, n)
		}
	}
	slices.Sort(ids)
	return ids
}
