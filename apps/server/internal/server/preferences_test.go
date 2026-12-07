package server

import (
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
