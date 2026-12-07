package server

import (
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCommentCounts(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string, mod time.Time) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	t0 := time.Unix(1_700_000_000, 0)
	write("1.json", `{"jikkyoId":"jk1","comments":[{"at":1,"text":"a"},{"at":2,"text":"b"}]}`, t0)
	write("2.json", `{"jikkyoId":"jk1","comments":[]}`, t0)          // 0 件は出さない
	write("3.pending.json", `{"recordedId":3,"jikkyoId":"jk1"}`, t0) // まだ保存していない
	write("4.json", `{"comments":[`, t0)                             // 壊れたファイルは飛ばす
	srv := &Server{cfg: Config{CommentsDir: dir, Logger: slog.New(slog.DiscardHandler)}}

	if got := srv.commentCounts(); !maps.Equal(got, map[string]int{"1": 2}) {
		t.Fatalf("数: %v", got)
	}

	// 書き換えたら数え直し、消えたら出さない
	write("1.json", `{"comments":[{"at":1,"text":"a"}]}`, t0.Add(time.Minute))
	write("5.json", `{"comments":[{"at":1,"text":"a"},{"at":2,"text":"b"},{"at":3,"text":"c"}]}`, t0)
	if err := os.Remove(filepath.Join(dir, "2.json")); err != nil {
		t.Fatal(err)
	}
	if got := srv.commentCounts(); !maps.Equal(got, map[string]int{"1": 1, "5": 3}) {
		t.Fatalf("数え直し: %v", got)
	}

	if got := (&Server{cfg: Config{Logger: slog.New(slog.DiscardHandler)}}).commentCounts(); len(got) != 0 {
		t.Fatalf("コメントのフォルダがなければ空: %v", got)
	}
}
