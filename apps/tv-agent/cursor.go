package main

// マウスカーソルを消す。cage はカーソルを消す設定を持たず、Chromium がカーソルを決めるまで（ページで cursor: none に
// していても、マウスを動かすまで）自分のカーソルを描く。透明なカーソルだけのテーマを作り、cage と Chromium に使わせる

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
)

const hiddenCursorTheme = "kagami-hidden"

// cage（wlroots）と Chromium が使うカーソルの名前
var cursorNames = []string{"default", "left_ptr", "pointer", "text", "hand2", "xterm"}

// transparentXcursor は 1x1 の透明な画像だけの Xcursor ファイル
func transparentXcursor() []byte {
	var b bytes.Buffer
	w := func(v ...uint32) {
		for _, x := range v {
			_ = binary.Write(&b, binary.LittleEndian, x)
		}
	}
	const (
		headerSize = 16
		tocSize    = 12
		imageType  = 0xfffd0002
		size       = 1
	)
	b.WriteString("Xcur")
	w(headerSize, 0x10000, 1)                // ヘッダーの大きさ、版、目次の数
	w(imageType, size, headerSize+tocSize)   // 目次: 画像、大きさ、位置
	w(36, imageType, size, 1, 1, 1, 0, 0, 0) // 画像のヘッダー: 大きさ、種類、大きさ、版、幅、高さ、ホットスポット x・y、遅延
	w(0)                                     // ARGB の 1 画素（透明）
	return b.Bytes()
}

// hiddenCursorEnv は透明なカーソルのテーマを dir に書き、それを使わせる環境変数を返す
func hiddenCursorEnv(dir string) ([]string, error) {
	cursors := filepath.Join(dir, hiddenCursorTheme, "cursors")
	if err := os.MkdirAll(cursors, 0o755); err != nil {
		return nil, err
	}
	data := transparentXcursor()
	for _, name := range cursorNames {
		if err := os.WriteFile(filepath.Join(cursors, name), data, 0o644); err != nil {
			return nil, err
		}
	}
	return []string{"XCURSOR_PATH=" + dir, "XCURSOR_THEME=" + hiddenCursorTheme, "XCURSOR_SIZE=1"}, nil
}
