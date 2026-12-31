package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
)

// ユーザーごとの表示の設定（テーマ、字幕や実況コメントの表示など）。どの端末で開いても同じ設定にする。
// 画面はブラウザにも同じ値を残し、開いたときは server の値を優先する。
// 項目ごとに保存して、別の端末で別の項目を変えても上書きし合わないようにする。
// 値は画面がブラウザに保存するのと同じ文字列（on / off や JSON）で持つ

var ErrInvalidPreference = errors.New("設定の値が正しくありません")

// preferenceValidators は保存してよい項目と、値の確かめ方（キーは画面のブラウザの保存先と同じ）
var preferenceValidators = map[string]func(string) bool{
	"kagami.theme":           oneOf("system", "light", "dark"),
	"kagami.captions":        oneOf("on", "off"),
	"kagami.comments":        oneOf("on", "off"),
	"kagami.showSubChannels": oneOf("on", "off"),
	// 番組表や放送中の一覧に出さないチャンネルの ID
	"kagami.hiddenChannels":       channelIDs,
	"kagami.player.clock":         oneOf("on", "off"),
	"kagami.player.beforeProgram": oneOf("on", "off"),
	"kagami.player.unrecorded":    oneOf("on", "off"),
	"kagami.player.autoSkipCm":    oneOf("on", "off"),
	"kagami.player.cmDetection":   oneOf("on", "off"),
	"kagami.experimental.show":    oneOf("on", "off"),
	"kagami.commentAppearance": jsonObject(map[string]func(any) bool{
		"opacity":   numberIn(0.1, 1),
		"scale":     numberIn(0.5, 2),
		"heatmap":   isBool,
		"colors":    isBool,
		"sizes":     isBool,
		"positions": isBool,
	}),
	"kagami.commentList.open": oneOf("on", "off"),
	"kagami.commentList.columns": jsonObject(map[string]func(any) bool{
		"no":     isBool,
		"icon":   isBool,
		"name":   isBool,
		"userId": isBool,
		"badge":  isBool,
		"time":   isBool,
	}),
	// CM の区間を再生している間の音量と映像の明るさ（0〜100 %）
	"kagami.player.cmEffect": jsonObject(map[string]func(any) bool{
		"volume":     numberIn(0, 100),
		"brightness": numberIn(0, 100),
	}),
	"kagami.screenshot.overlay": jsonObject(map[string]func(any) bool{
		"captions": isBool,
		"comments": isBool,
		"clock":    isBool,
	}),
	// 受け取る通知の種類（server の notify.go の notifyRecordFailed など）
	"kagami.notifications": jsonObject(map[string]func(any) bool{
		"recordFailed": isBool,
		"conflict":     isBool,
		"storage":      isBool,
	}),
	// キーボードのショートカットのうち、既定から変えた分（操作ごとのキーの一覧）
	"kagami.shortcuts": shortcutOverrides,
}

// shortcutCommands はキーを変えられる操作（画面の lib/shortcuts.ts の DEFINITIONS と同じ）
var shortcutCommands = map[string]bool{
	"playPause":   true,
	"seekBack":    true,
	"seekForward": true,
	"live":        true,
	"skipCm":      true,
	"volumeUp":    true,
	"volumeDown":  true,
	"mute":        true,
	"captions":    true,
	"comments":    true,
	"fullscreen":  true,
	"pip":         true,
	"screenshot":  true,
	"clip":        true,
	// データ放送のリモコンのキー
	"dataUp":     true,
	"dataDown":   true,
	"dataLeft":   true,
	"dataRight":  true,
	"dataEnter":  true,
	"dataBack":   true,
	"dataBlue":   true,
	"dataRed":    true,
	"dataGreen":  true,
	"dataYellow": true,
	"data0":      true,
	"data1":      true,
	"data2":      true,
	"data3":      true,
	"data4":      true,
	"data5":      true,
	"data6":      true,
	"data7":      true,
	"data8":      true,
	"data9":      true,
	"data10":     true,
	"data11":     true,
	"data12":     true,
}

const (
	// 1 つの操作に割り当てられるキーの数と、キー 1 つの文字列の長さ（画面と同じ）
	maxShortcutKeys      = 3
	maxShortcutKeyLength = 32
)

// shortcutOverrides は、知っている操作ごとに、キーの文字列の配列を持つ JSON のオブジェクトか
func shortcutOverrides(v string) bool {
	var obj map[string][]string
	dec := json.NewDecoder(bytes.NewReader([]byte(v)))
	if err := dec.Decode(&obj); err != nil || obj == nil || dec.More() {
		return false
	}
	for command, keys := range obj {
		if !shortcutCommands[command] || keys == nil || len(keys) > maxShortcutKeys {
			return false
		}
		for _, k := range keys {
			if k == "" || len(k) > maxShortcutKeyLength {
				return false
			}
		}
	}
	return true
}

// channelIDs はチャンネルの ID（正の整数）の配列か
func channelIDs(v string) bool {
	var ids []int64
	dec := json.NewDecoder(bytes.NewReader([]byte(v)))
	if err := dec.Decode(&ids); err != nil || ids == nil || dec.More() {
		return false
	}
	for _, id := range ids {
		if id <= 0 {
			return false
		}
	}
	return true
}

const maxPreferenceLen = 1024

// preferenceMaxLen は maxPreferenceLen より長くてよい項目（ショートカットはすべての操作のキーを変えると長くなる）
var preferenceMaxLen = map[string]int{
	"kagami.shortcuts": 8192,
	// BS/CS まであると 100 を超えるチャンネルを隠すことがある（ID は 10 桁まで）
	"kagami.hiddenChannels": 8192,
}

func oneOf(values ...string) func(string) bool {
	return func(v string) bool {
		for _, x := range values {
			if v == x {
				return true
			}
		}
		return false
	}
}

func isBool(v any) bool { _, ok := v.(bool); return ok }

func numberIn(lo, hi float64) func(any) bool {
	return func(v any) bool {
		n, ok := v.(float64)
		return ok && n >= lo && n <= hi
	}
}

// jsonObject は fields だけを持つ JSON のオブジェクトか（足りない項目は画面が既定にする）
func jsonObject(fields map[string]func(any) bool) func(string) bool {
	return func(v string) bool {
		var obj map[string]any
		dec := json.NewDecoder(bytes.NewReader([]byte(v)))
		if err := dec.Decode(&obj); err != nil || obj == nil || dec.More() {
			return false
		}
		for k, x := range obj {
			check, ok := fields[k]
			if !ok || !check(x) {
				return false
			}
		}
		return true
	}
}

// Preferences はユーザーの表示の設定（保存した項目だけ）
func (s *Store) Preferences(userID string) map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.d.Preferences[userID])
}

// SetPreference は 1 項目を保存する
func (s *Store) SetPreference(userID, key, value string) error {
	check, ok := preferenceValidators[key]
	limit := maxPreferenceLen
	if n, ok := preferenceMaxLen[key]; ok {
		limit = n
	}
	if !ok || len(value) > limit || !check(value) {
		return ErrInvalidPreference
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.findLocked(userID) == nil {
		return ErrNotFound
	}
	if s.d.Preferences == nil {
		s.d.Preferences = map[string]map[string]string{}
	}
	if s.d.Preferences[userID] == nil {
		s.d.Preferences[userID] = map[string]string{}
	}
	s.d.Preferences[userID][key] = value
	return s.saveLocked()
}
