package store

import (
	"slices"
	"strconv"
)

// Trashed はゴミ箱に入れた録画。EPGStation では保護して残し、期限が過ぎたら消す
type Trashed struct {
	// ゴミ箱に入れた時刻（Unix ミリ秒）と、入れたユーザーの ID
	TrashedAt int64  `json:"trashedAt"`
	By        string `json:"by,omitempty"`
	// 入れたときの番組の情報。ゴミ箱の一覧に出し、消す前に同じ録画かを確かめる（startAt）
	Name      string `json:"name"`
	ChannelID int64  `json:"channelId"`
	StartAt   int64  `json:"startAt"`
	EndAt     int64  `json:"endAt"`
	Size      int64  `json:"size"`
	Thumbnail int64  `json:"thumbnail,omitempty"`
	// VideoFiles は録画のファイルの ID。ファイルの ID だけで読みに来たときに、ゴミ箱の録画かを確かめる
	VideoFiles []int64 `json:"videoFiles,omitempty"`
}

// TrashRecorded は録画をゴミ箱に入れる
func (s *Store) TrashRecorded(recordedID int64, t Trashed) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Trash[recKey(recordedID)] = t
	return s.saveLocked()
}

// RestoreRecorded は録画をゴミ箱から出す
func (s *Store) RestoreRecorded(recordedID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := recKey(recordedID)
	if _, ok := s.d.Trash[key]; !ok {
		return nil
	}
	delete(s.d.Trash, key)
	return s.saveLocked()
}

// SetTrashedVideoFiles はゴミ箱の録画のファイルの ID を入れ直す。もうゴミ箱になければ何もしない
func (s *Store) SetTrashedVideoFiles(recordedID int64, files []int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := recKey(recordedID)
	t, ok := s.d.Trash[key]
	if !ok || slices.Equal(t.VideoFiles, files) {
		return nil
	}
	t.VideoFiles = slices.Clone(files)
	s.d.Trash[key] = t
	return s.saveLocked()
}

// IsTrashedVideoFile は、ファイルがゴミ箱の録画のものなら true
func (s *Store) IsTrashedVideoFile(videoFileID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.d.Trash {
		if slices.Contains(t.VideoFiles, videoFileID) {
			return true
		}
	}
	return false
}

// TrashedRecorded はゴミ箱にある録画を返す
func (s *Store) TrashedRecorded(recordedID int64) (Trashed, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.d.Trash[recKey(recordedID)]
	return t, ok
}

// Trash はゴミ箱にあるすべての録画（録画 ID → 記録）
func (s *Store) Trash() map[int64]Trashed {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[int64]Trashed, len(s.d.Trash))
	for key, t := range s.d.Trash {
		if id, err := strconv.ParseInt(key, 10, 64); err == nil {
			out[id] = t
		}
	}
	return out
}

// IsTrashed は録画がゴミ箱にあれば true
func (s *Store) IsTrashed(recordedID int64) bool {
	_, ok := s.TrashedRecorded(recordedID)
	return ok
}
