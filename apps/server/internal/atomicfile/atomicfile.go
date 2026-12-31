// Package atomicfile は、途中で止まっても壊れたファイルを残さない書き込み
package atomicfile

import (
	"os"
	"path/filepath"
)

// Write は name の中身を data に置き換える。読む側に見えるのは前の中身か新しい中身のどちらかだけ。
// 名前を変える前にディスクへ書き切るので、直後に電源が落ちても空や書きかけのファイルにならない。
// 一時ファイルの名前は毎回変えるので、同じ name に同時に書いても混ざらない
func Write(name string, data []byte) error {
	dir := filepath.Dir(name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// CreateTemp の権限は 0600
	f, err := os.CreateTemp(dir, filepath.Base(name)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), name)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}
