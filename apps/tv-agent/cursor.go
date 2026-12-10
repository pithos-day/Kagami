package main

// マウスカーソルを消す。cage はカーソルを消す設定を持たず、ページで cursor: none にしていても、
// マウスを動かすと自分のカーソルを描く。Pi では CEC の入力デバイス（vc4-hdmi）が相対移動の軸を持つので、
// マウスをつないでいなくても cage はポインタがあるものとして扱う。
//
// cage（wlroots）はテーマの名前を指定せずにカーソルを読むので、XCURSOR_PATH の中の default というテーマを使い、
// 見つからなければ wlroots に組み込みの矢印を描く（XCURSOR_THEME は見ない）。
// そこで透明なカーソルだけのテーマを default という名前で作り、XCURSOR_PATH をそこだけにする。
// Chromium も同じテーマを使う（XCURSOR_THEME）

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
)

// cage は名前を指定せずに読むので、default でなければならない
const hiddenCursorTheme = "default"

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
