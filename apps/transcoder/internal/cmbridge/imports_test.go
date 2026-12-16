package cmbridge

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestCMPackagesStandAlone は、CM を見分けるパッケージが transcoder のほかの部分を import していないことを確かめる
// （別のリポジトリに分けられるように保つ）。transcoder の持ち物が要るときは、interface で受けてこのパッケージでつなぐ
func TestCMPackagesStandAlone(t *testing.T) {
	const internal = "github.com/pithos-day/kagami/apps/transcoder/internal/"
	// CM を見分けるパッケージと、分けるときに一緒に持っていく小さいパッケージ（ほかに依存しない）
	allowed := map[string]bool{
		"cmprint": true, "cmvprint": true, "cmsignal": true, "cmlibrary": true,
		"atomicfile": true, "tailbuf": true, "xmath": true,
	}
	checked := 0
	for _, pkg := range []string{"cmprint", "cmvprint", "cmsignal", "cmlibrary", "atomicfile", "tailbuf", "xmath"} {
		files, err := filepath.Glob(filepath.Join("..", pkg, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s の Go のファイルがありません: %v", pkg, err)
		}
		for _, file := range files {
			f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			checked++
			for _, imp := range f.Imports {
				path, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					t.Fatal(err)
				}
				// 標準ライブラリ（ドメインのないパス）はよい。それ以外は、上のパッケージだけ（外のモジュールも使わない）
				if !strings.Contains(strings.SplitN(path, "/", 2)[0], ".") {
					continue
				}
				if name, ok := strings.CutPrefix(path, internal); !ok || !allowed[name] {
					t.Errorf("%s が %s を import しています", file, path)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("調べたファイルがありません")
	}
}
