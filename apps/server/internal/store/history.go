package store

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	HistoryLive     = "live"
	HistoryRecorded = "recorded"

	// 1 人が残せる履歴の上限。超えたら古いものから消す
	historyMax = 1000
	// 保持期間の既定（日）と上限。0 は無制限
	DefaultHistoryRetentionDays = 90
	maxHistoryRetentionDays     = 3650
	maxHistoryNameLen           = 200
)

// HistoryEntry は視聴履歴の 1 件。番組の情報は見たときのものを残す（録画を消しても一覧に出せるように）
type HistoryEntry struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	RecordedID int64  `json:"recordedId,omitempty"`
	ChannelID  int64  `json:"channelId"`
	ProgramID  int64  `json:"programId,omitempty"`
	Name       string `json:"name"`
	StartAt    int64  `json:"startAt"`
	EndAt      int64  `json:"endAt"`
	// WatchedAt は最後に見た時刻（Unix ミリ秒）
	WatchedAt int64 `json:"watchedAt"`
	// Thumbnail はサムネイルを保存した時刻（Unix ミリ秒）。0 ならサムネイルはない
	Thumbnail int64 `json:"thumbnail,omitempty"`
}

var (
	ErrInvalidHistory          = errors.New("視聴履歴の番組の情報が正しくありません")
	ErrHistoryNotFound         = errors.New("視聴履歴が見つかりません")
	ErrInvalidHistoryRetention = fmt.Errorf("保持期間は 0（無制限）〜%d 日にしてください", maxHistoryRetentionDays)
)

// sameProgram は同じ番組・録画を見た履歴か。ライブは番組（チャンネルと開始時刻）、録画は録画 ID で見分ける
func (e HistoryEntry) sameProgram(o HistoryEntry) bool {
	if e.Kind != o.Kind {
		return false
	}
	if e.Kind == HistoryRecorded {
		return e.RecordedID == o.RecordedID
	}
	return e.ChannelID == o.ChannelID && e.StartAt == o.StartAt
}

func (e HistoryEntry) valid() bool {
	n := utf8.RuneCountInString(e.Name)
	switch {
	case e.Kind != HistoryLive && e.Kind != HistoryRecorded:
		return false
	case e.Kind == HistoryRecorded && e.RecordedID <= 0:
		return false
	case n == 0 || n > maxHistoryNameLen || strings.ContainsAny(e.Name, "\n\r"):
		return false
	}
	return e.ChannelID >= 0 && e.StartAt > 0 && e.EndAt >= e.StartAt
}

// RecordHistory は見たことを記録する。同じ番組・録画の履歴があれば見た時刻を新しくして先頭に移す。
// 上限を超えて消した履歴を removed に返す（サムネイルを消すため）
func (s *Store) RecordHistory(userID string, e HistoryEntry) (saved HistoryEntry, removed []string, err error) {
	if !e.valid() {
		return HistoryEntry{}, nil, ErrInvalidHistory
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.findLocked(userID) == nil {
		return HistoryEntry{}, nil, ErrNotFound
	}
	list := s.d.History[userID]
	e.WatchedAt = s.now().UnixMilli()
	e.ID, e.Thumbnail = newID(8), 0
	if i := slices.IndexFunc(list, e.sameProgram); i >= 0 {
		e.ID, e.Thumbnail = list[i].ID, list[i].Thumbnail
		list = slices.Delete(list, i, i+1)
	}
	list = append([]HistoryEntry{e}, list...)
	if len(list) > historyMax {
		for _, old := range list[historyMax:] {
			removed = append(removed, old.ID)
		}
		list = list[:historyMax]
	}
	s.d.History[userID] = list
	return e, removed, s.saveLocked()
}

// History は自分の視聴履歴（新しい順）
func (s *Store) History(userID string) []HistoryEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.d.History[userID])
}

// HistoryEntry は自分の履歴の 1 件
func (s *Store) HistoryEntry(userID, id string) (HistoryEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.d.History[userID], func(e HistoryEntry) bool { return e.ID == id })
	if i < 0 {
		return HistoryEntry{}, false
	}
	return s.d.History[userID][i], true
}

// SetHistoryThumbnail はサムネイルを保存した時刻を記録する
func (s *Store) SetHistoryThumbnail(userID, id string, version int64) (HistoryEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.d.History[userID]
	i := slices.IndexFunc(list, func(e HistoryEntry) bool { return e.ID == id })
	if i < 0 {
		return HistoryEntry{}, ErrHistoryNotFound
	}
	list[i].Thumbnail = version
	return list[i], s.saveLocked()
}

// DeleteHistory は自分の履歴を消す。id が空ならすべて消す。消した履歴の ID を返す
func (s *Store) DeleteHistory(userID, id string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.d.History[userID]
	var removed []string
	kept := slices.DeleteFunc(slices.Clone(list), func(e HistoryEntry) bool {
		if id == "" || e.ID == id {
			removed = append(removed, e.ID)
			return true
		}
		return false
	})
	if id != "" && len(removed) == 0 {
		return nil, ErrHistoryNotFound
	}
	if len(kept) == 0 {
		delete(s.d.History, userID)
	} else {
		s.d.History[userID] = kept
	}
	return removed, s.saveLocked()
}

// PruneHistory は保持期間を過ぎた履歴を消す。消した履歴をユーザーごとに返す（サムネイルを消すため）
func (s *Store) PruneHistory(nowMilli int64) (map[string][]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	days := s.historyRetentionLocked()
	if days == 0 {
		return nil, nil
	}
	before := nowMilli - int64(days)*24*60*60*1000
	removed := map[string][]string{}
	for userID, list := range s.d.History {
		kept := slices.DeleteFunc(slices.Clone(list), func(e HistoryEntry) bool {
			if e.WatchedAt < before {
				removed[userID] = append(removed[userID], e.ID)
				return true
			}
			return false
		})
		if len(kept) == len(list) {
			continue
		}
		if len(kept) == 0 {
			delete(s.d.History, userID)
		} else {
			s.d.History[userID] = kept
		}
	}
	if len(removed) == 0 {
		return nil, nil
	}
	return removed, s.saveLocked()
}

func (s *Store) historyRetentionLocked() int {
	if s.d.HistoryRetentionDays == nil {
		return DefaultHistoryRetentionDays
	}
	return *s.d.HistoryRetentionDays
}

// HistoryRetentionDays は視聴履歴を残す日数。0 なら無制限
func (s *Store) HistoryRetentionDays() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.historyRetentionLocked()
}

func (s *Store) SetHistoryRetentionDays(days int) error {
	if days < 0 || days > maxHistoryRetentionDays {
		return ErrInvalidHistoryRetention
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.HistoryRetentionDays = &days
	return s.saveLocked()
}
