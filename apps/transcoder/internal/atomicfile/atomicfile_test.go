package atomicfile

import (
	"os"
	"path/filepath"
	"testing"
)

// TestWrite は、書いた中身で置き換わり、途中のファイルが残らないことを確かめる
func TestWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.json")
	for _, data := range []string{"first", "second"} {
		if err := Write(path, []byte(data)); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != data {
			t.Fatalf("%q %v", b, err)
		}
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("途中のファイルが残った: %v", err)
	}
}
