// Package atomicfile は、電源が落ちても書きかけや空のファイルを残さないようにファイルを書く
package atomicfile

import (
	"os"
	"path/filepath"
)

// Write は path に data を書く。別の名前に書いてディスクに確定させてから置き換え、置き換えたこともディスクに確定させる
// （確定させずに置き換えると、電源が落ちたときに中身が空のファイルが残ることがある）
func Write(path string, data []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
