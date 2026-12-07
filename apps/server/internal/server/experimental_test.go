package server

import (
	"log/slog"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

func TestExperimentalAPI(t *testing.T) {
	u, _ := url.Parse("http://127.0.0.1:1")
	s := newTestStore(t)
	e := &env{t: t, store: s}
	cfg := Config{EPGStationURL: u, TranscoderURL: u, Logger: slog.New(slog.DiscardHandler)}
	e.srv = httptest.NewServer(New(cfg, s))
	t.Cleanup(e.srv.Close)
	admin := e.client()
	if code, body := e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`); code != 200 {
		t.Fatalf("初期設定: %d %s", code, body)
	}
	if _, err := s.CreateUser("member", "password1", store.Member); err != nil {
		t.Fatal(err)
	}
	member := e.login("member", "password1")

	// 既定はオフ。一般ユーザーも読める
	if code, body := e.do(member, "GET", "/api/kagami/experimental", ""); code != 200 || !strings.Contains(body, `"enabled":false`) {
		t.Fatalf("既定はオフ: %d %s", code, body)
	}
	// 変えられるのは管理者だけ
	if code, _ := e.do(member, "PUT", "/api/kagami/experimental", `{"enabled":true}`); code != 403 {
		t.Fatalf("一般ユーザーは変えられない: %d", code)
	}
	if code, _ := e.do(admin, "PUT", "/api/kagami/experimental", `{}`); code != 400 {
		t.Fatalf("enabled がなければ断る: %d", code)
	}
	if code, body := e.do(admin, "PUT", "/api/kagami/experimental", `{"enabled":true}`); code != 200 || !strings.Contains(body, `"enabled":true`) {
		t.Fatalf("有効にする: %d %s", code, body)
	}
	if code, body := e.do(member, "GET", "/api/kagami/experimental", ""); code != 200 || !strings.Contains(body, `"enabled":true`) {
		t.Fatalf("有効にしたら一般ユーザーにも見える: %d %s", code, body)
	}
}
