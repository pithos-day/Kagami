package main

// TV が消えているとき（HDMI の接続が切れているとき）の画面。
// 出す画面が 1 つもないと、Chromium は画面ができるのを待って起動しない。視聴用ページがつながらないので、
// スマホから TV をつけることもできなくなる。そこで仮の画面（headless）を持たせて起動し、TV がついたらそちらに移す

import (
	"os"
	"path/filepath"
	"strings"
)

// noDisplay は、画面の口があるのに、どれもつながっていないか。root は /（テストでは一時ディレクトリ）。
// 口が見つからなければ、調べられない環境とみなして false
func noDisplay(root string) bool {
	paths, _ := filepath.Glob(filepath.Join(root, "sys/class/drm/card*-*/status"))
	found := false
	for _, path := range paths {
		if strings.Contains(path, "-Writeback-") {
			continue
		}
		status, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if strings.TrimSpace(string(status)) == "connected" {
			return false
		}
		found = true
	}
	return found
}

// withVirtualDisplay は cage に仮の画面も持たせる引数と環境変数を返す。cage でなければ何もしない。
// -m last で最後につながった画面だけを使うので、TV がつけば TV だけに映り、消えれば仮の画面に戻る。
// 仮の画面が「最後」にならないよう、headless を先に書く
func withVirtualDisplay(argv []string) (cmd, env []string) {
	if filepath.Base(argv[0]) != "cage" {
		return argv, nil
	}
	cmd = append([]string{argv[0], "-m", "last"}, argv[1:]...)
	return cmd, []string{"WLR_BACKENDS=headless,drm,libinput", "WLR_HEADLESS_OUTPUTS=1"}
}
