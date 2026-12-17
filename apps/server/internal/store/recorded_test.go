package store

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestRecordedMeta(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kagami.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := s.Setup("alice", "password1")
	b, _ := s.CreateUser("bob", "password1", Member)

	if err := s.SetRecordedOwner(1, a.ID); err != nil {
		t.Fatal(err)
	}
	_ = s.SetRecordedOwner(1, b.ID) // 一度決まったら変えない
	_ = s.SetFavorite(1, a.ID, true)
	_ = s.SetFavorite(1, b.ID, true)
	_ = s.SetFavorite(1, b.ID, true) // 二重には数えない
	_ = s.SetFavorite(2, b.ID, true)
	_ = s.SetFavorite(2, b.ID, false)
	if err := s.SetProgress(a.ID, 1, 12.34); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProgress(a.ID, 1, -1); err == nil {
		t.Fatal("負の位置は断る")
	}

	// ファイルから読み直しても同じ
	s, _ = Open(path)
	m := s.RecordedMeta(a.ID)
	if m.Owners["1"] != a.ID || m.Favorites["1"] != 2 || m.Favorites["2"] != 0 || !slices.Equal(m.MyFavorites, []string{"1"}) || m.Progress["1"] != 12.3 {
		t.Fatalf("録画の記録: %+v", m)
	}
	if m := s.RecordedMeta(b.ID); len(m.Progress) != 0 {
		t.Fatalf("視聴位置は人ごと: %+v", m)
	}

	// ユーザーを消すと、その人のお気に入りと視聴位置は消え、予約した人は空になる
	_ = s.SetRole(a.ID, Admin)
	if err := s.AddClip(Clip{ID: "c1", Title: "場面"}); err != nil {
		t.Fatal(err)
	}
	_ = s.SetClipFavorite("c1", a.ID, true)
	_ = s.SetClipFavorite("c1", b.ID, true)
	if err := s.DeleteUser(b.ID); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.Clip("c1"); !slices.Equal(c.Favorites, []string{a.ID}) {
		t.Fatalf("消したユーザーのクリップのお気に入りは残さない: %v", c.Favorites)
	}
	if m := s.RecordedMeta(a.ID); m.Favorites["1"] != 1 {
		t.Fatalf("消したユーザーのお気に入りは数えない: %+v", m)
	}

	if err := s.ForgetRecorded(1); err != nil {
		t.Fatal(err)
	}
	if m := s.RecordedMeta(a.ID); len(m.Owners)+len(m.Favorites)+len(m.Progress) != 0 || len(s.KnownRecorded()) != 0 {
		t.Fatalf("消えた録画の記録は残さない: %+v", m)
	}
}
