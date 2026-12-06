package store

import (
	"errors"
	"testing"
	"time"
)

func TestHistory(t *testing.T) {
	s, path := open(t)
	u, err := s.Setup("pithos", "password1")
	if err != nil {
		t.Fatal(err)
	}
	now := time.UnixMilli(1_000_000_000_000)
	s.now = func() time.Time { return now }

	live := HistoryEntry{Kind: HistoryLive, ChannelID: 1, ProgramID: 10, Name: "ニュース", StartAt: 100, EndAt: 200}
	first, _, err := s.RecordHistory(u.ID, live)
	if err != nil {
		t.Fatal(err)
	}
	rec := HistoryEntry{Kind: HistoryRecorded, RecordedID: 5, ChannelID: 2, Name: "ドラマ", StartAt: 100, EndAt: 200}
	if _, _, err := s.RecordHistory(u.ID, rec); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetHistoryThumbnail(u.ID, first.ID, 7); err != nil {
		t.Fatal(err)
	}

	// 同じ番組をもう一度見たら、同じ履歴を先頭に移し、サムネイルは残す
	now = now.Add(time.Hour)
	again, _, err := s.RecordHistory(u.ID, live)
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != first.ID || again.Thumbnail != 7 || again.WatchedAt != now.UnixMilli() {
		t.Fatalf("同じ番組の履歴を使う: %+v", again)
	}
	s, _ = Open(path)
	s.now = func() time.Time { return now }
	if h := s.History(u.ID); len(h) != 2 || h[0].ID != first.ID || h[1].Name != "ドラマ" {
		t.Fatalf("読み直しても新しい順に残る: %+v", h)
	}

	if _, _, err := s.RecordHistory(u.ID, HistoryEntry{Kind: "x", Name: "a", StartAt: 1, EndAt: 2}); !errors.Is(err, ErrInvalidHistory) {
		t.Fatalf("種類が正しくなければ断る: %v", err)
	}
	if _, _, err := s.RecordHistory(u.ID, HistoryEntry{Kind: HistoryRecorded, Name: "a", StartAt: 1, EndAt: 2}); !errors.Is(err, ErrInvalidHistory) {
		t.Fatalf("録画 ID がなければ断る: %v", err)
	}

	// 既定は 90 日。過ぎたものだけを消す
	if s.HistoryRetentionDays() != DefaultHistoryRetentionDays {
		t.Fatalf("既定の保持期間: %d", s.HistoryRetentionDays())
	}
	removed, err := s.PruneHistory(now.Add(90*24*time.Hour - time.Minute).UnixMilli())
	if err != nil || len(removed[u.ID]) != 1 {
		t.Fatalf("1 時間前に見た録画だけ消える: %v %v", removed, err)
	}
	if h := s.History(u.ID); len(h) != 1 || h[0].Kind != HistoryLive {
		t.Fatalf("残り: %+v", h)
	}

	// 無制限なら消さない
	if err := s.SetHistoryRetentionDays(0); err != nil {
		t.Fatal(err)
	}
	if removed, _ := s.PruneHistory(now.Add(10000 * 24 * time.Hour).UnixMilli()); len(removed) != 0 {
		t.Fatalf("無制限なら消さない: %v", removed)
	}
	if err := s.SetHistoryRetentionDays(-1); !errors.Is(err, ErrInvalidHistoryRetention) {
		t.Fatalf("マイナスは断る: %v", err)
	}

	if _, err := s.DeleteHistory(u.ID, "nope"); !errors.Is(err, ErrHistoryNotFound) {
		t.Fatalf("ない履歴: %v", err)
	}
	if ids, err := s.DeleteHistory(u.ID, ""); err != nil || len(ids) != 1 || len(s.History(u.ID)) != 0 {
		t.Fatalf("すべて消す: %v %v", ids, err)
	}
}

func TestHistoryLimit(t *testing.T) {
	s, _ := open(t)
	u, _ := s.Setup("pithos", "password1")
	var removed []string
	for i := range historyMax + 1 {
		_, r, err := s.RecordHistory(u.ID, HistoryEntry{Kind: HistoryRecorded, RecordedID: int64(i + 1), Name: "a", StartAt: 1, EndAt: 2})
		if err != nil {
			t.Fatal(err)
		}
		removed = append(removed, r...)
	}
	h := s.History(u.ID)
	if len(h) != historyMax || len(removed) != 1 || h[len(h)-1].RecordedID != 2 {
		t.Fatalf("上限を超えたら古いものから消す: %d %v", len(h), removed)
	}
}
