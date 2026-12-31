package atomicfile

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestWrite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new")
	name := filepath.Join(dir, "a.json")
	for _, want := range []string{"1つ目", "2"} {
		if err := Write(name, []byte(want)); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(name); string(b) != want {
			t.Fatalf("中身: %q", b)
		}
	}
	if info, _ := os.Stat(name); info.Mode().Perm() != 0o600 {
		t.Fatalf("権限: %v", info.Mode())
	}
}

func TestWriteConcurrent(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "a")
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			if err := Write(name, bytes.Repeat([]byte{byte('a' + i)}, 1<<16*(i+1))); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	b, _ := os.ReadFile(name)
	if len(b) == 0 || len(b) != 1<<16*int(b[0]-'a'+1) || len(bytes.Trim(b, string(b[:1]))) != 0 {
		t.Fatalf("別の書き込みと混ざった: %d バイト", len(b))
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("一時ファイルが残った: %v", entries)
	}
}

func TestWriteFailureLeavesNoTemp(t *testing.T) {
	dir := t.TempDir()
	// 同じ名前のディレクトリがあると、名前を変えられない
	name := filepath.Join(dir, "a")
	if err := os.Mkdir(name, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Write(name, []byte("x")); err == nil {
		t.Fatal("失敗するはず")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("一時ファイルが残った: %v", entries)
	}
}
