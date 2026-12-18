package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestPreferencesPerUser(t *testing.T) {
	e := newEnv(t)
	admin := e.client()
	e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`)
	e.do(admin, "POST", "/api/users", `{"name":"家族","password":"password1"}`)
	member := e.login("家族", "password1")

	if code, body := e.do(admin, "GET", "/api/kagami/preferences", ""); code != 200 || strings.TrimSpace(body) != "{}" {
		t.Fatalf("保存していなければ空: %d %s", code, body)
	}
	if code, body := e.do(admin, "PUT", "/api/kagami/preferences/kagami.theme", `{"value":"dark"}`); code != 204 {
		t.Fatalf("保存する: %d %s", code, body)
	}
	if code, _ := e.do(admin, "PUT", "/api/kagami/preferences/kagami.theme", `{"value":"blue"}`); code != 400 {
		t.Fatalf("正しくない値は断る: %d", code)
	}
	if code, _ := e.do(e.client(), "PUT", "/api/kagami/preferences/kagami.theme", `{"value":"dark"}`); code != 401 {
		t.Fatalf("ログインしていなければ断る: %d", code)
	}
	if _, body := e.do(admin, "GET", "/api/kagami/preferences", ""); !strings.Contains(body, `"kagami.theme":"dark"`) {
		t.Fatalf("自分の設定: %s", body)
	}
	// ほかのユーザーには効かない
	if _, body := e.do(member, "GET", "/api/kagami/preferences", ""); strings.TrimSpace(body) != "{}" {
		t.Fatalf("ほかのユーザーの設定は見えない: %s", body)
	}
}

// すべての操作のキーを長い組み合わせに変えても保存できる（リクエストの本文は 4096 バイトを超える）
func TestPreferenceLongShortcuts(t *testing.T) {
	e := newEnv(t)
	admin := e.client()
	e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`)

	commands := []string{
		"playPause", "seekBack", "seekForward", "live", "skipCm", "volumeUp", "volumeDown", "mute",
		"captions", "comments", "fullscreen", "pip", "screenshot", "clip",
		"dataUp", "dataDown", "dataLeft", "dataRight", "dataEnter", "dataBack",
		"dataBlue", "dataRed", "dataGreen", "dataYellow",
	}
	for n := 0; n <= 12; n++ {
		commands = append(commands, fmt.Sprintf("data%d", n))
	}
	overrides := map[string][]string{}
	for _, c := range commands {
		for i := 0; i < 3; i++ {
			overrides[c] = append(overrides[c], fmt.Sprintf("ctrl+alt+shift+%d", i)+strings.Repeat("x", 16))
		}
	}
	value, _ := json.Marshal(overrides)
	body, _ := json.Marshal(map[string]string{"value": string(value)})
	if len(body) <= 4096 {
		t.Fatalf("本文が短い: %d", len(body))
	}
	if code, res := e.do(admin, "PUT", "/api/kagami/preferences/kagami.shortcuts", string(body)); code != 204 {
		t.Fatalf("長いショートカットを保存する（%d バイト）: %d %s", len(body), code, res)
	}
}
