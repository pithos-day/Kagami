package store

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestTrash(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kagami.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.TrashRecorded(1, Trashed{TrashedAt: 10, Name: "a", StartAt: 100}); err != nil {
		t.Fatal(err)
	}
	_ = s.TrashRecorded(2, Trashed{TrashedAt: 20, Name: "b"})

	// ファイルに残る
	s, _ = Open(path)
	if got, ok := s.TrashedRecorded(1); !ok || got.Name != "a" || got.StartAt != 100 {
		t.Fatalf("読み直しても残る: %+v %v", got, ok)
	}
	if !slices.Equal(s.KnownRecorded(), []int64{1, 2}) {
		t.Fatalf("ゴミ箱の録画も片付けの対象にする: %v", s.KnownRecorded())
	}

	if err := s.RestoreRecorded(1); err != nil || s.IsTrashed(1) {
		t.Fatalf("元に戻す: %v", err)
	}
	if err := s.ForgetRecorded(2); err != nil || s.IsTrashed(2) || len(s.Trash()) != 0 {
		t.Fatalf("録画が消えたらゴミ箱の記録も消す: %v %v", err, s.Trash())
	}
}
