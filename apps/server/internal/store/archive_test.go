package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestInitArchiveSince(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kagami.json")
	open := func(now int64) *Store {
		t.Helper()
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		s.now = func() time.Time { return time.UnixMilli(now) }
		return s
	}
	s := open(1000)
	if err := s.InitArchiveSince(); err != nil || s.ArchiveSince() != 1000 {
		t.Fatalf("初めて動かした時刻にする: %v %d", err, s.ArchiveSince())
	}
	// 起動し直しても変えない
	s = open(2000)
	if err := s.InitArchiveSince(); err != nil || s.ArchiveSince() != 1000 {
		t.Fatalf("決めた時刻を変えない: %v %d", err, s.ArchiveSince())
	}

	// この設定ができる前からエンコードしていたら、それまでどおり全部を対象にする
	path = filepath.Join(t.TempDir(), "kagami.json")
	s = open(1000)
	if err := s.SetArchive(1, Archive{State: ArchiveDone}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s = open(3000)
		if err := s.InitArchiveSince(); err != nil || s.ArchiveSince() != 0 || s.d.ArchiveSince == nil {
			t.Fatalf("前から使っていれば 0: %v %d", err, s.ArchiveSince())
		}
	}
}
