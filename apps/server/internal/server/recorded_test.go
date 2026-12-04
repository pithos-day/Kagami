package server

import (
	"log/slog"
	"strings"
	"testing"
)

func TestRecordedFavoriteAndProgress(t *testing.T) {
	e := newEnv(t)
	admin := e.client()
	e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`)

	if code, _ := e.do(admin, "PUT", "/api/kagami/recorded/3/favorite", ""); code != 204 {
		t.Fatalf("お気に入りにする: %d", code)
	}
	if code, _ := e.do(admin, "PUT", "/api/kagami/recorded/3/progress", `{"position":95.5}`); code != 204 {
		t.Fatalf("視聴位置を記録する: %d", code)
	}
	if code, _ := e.do(admin, "PUT", "/api/kagami/recorded/x/progress", `{"position":1}`); code != 400 {
		t.Fatalf("ID が数でなければ断る: %d", code)
	}
	code, body := e.do(admin, "GET", "/api/kagami/recorded-meta", "")
	if code != 200 || !strings.Contains(body, `"favorites":{"3":1}`) || !strings.Contains(body, `"myFavorites":["3"]`) || !strings.Contains(body, `"progress":{"3":95.5}`) {
		t.Fatalf("録画の記録: %d %s", code, body)
	}
	e.do(admin, "DELETE", "/api/kagami/recorded/3/favorite", "")
	if _, body := e.do(admin, "GET", "/api/kagami/recorded-meta", ""); !strings.Contains(body, `"favorites":{}`) {
		t.Fatalf("お気に入りを外す: %s", body)
	}
	if code, _ := e.do(e.client(), "GET", "/api/kagami/recorded-meta", ""); code != 401 {
		t.Fatalf("ログインが要る: %d", code)
	}
}

func TestMatchOwners(t *testing.T) {
	e := newEnv(t)
	a, _ := e.store.Setup("alice", "password1")
	b, _ := e.store.CreateUser("bob", "password1", "user")
	_ = e.store.SetReserveOwner(10, a.ID)
	_ = e.store.SetRuleOwner(3, b.ID)
	srv := &Server{store: e.store, cfg: Config{Logger: slog.New(slog.DiscardHandler)}}
	rule := int64(3)
	recs := []recordingProgram{
		{ID: 1, ChannelID: 5, StartAt: 1000},
		{ID: 2, ChannelID: 6, StartAt: 2000},
		{ID: 3, ChannelID: 7, StartAt: 3000},
	}
	reserves := []reserveSlot{
		{ID: 10, ChannelID: 5, StartAt: 1000},
		{ID: 11, RuleID: &rule, ChannelID: 6, StartAt: 2000},
		{ID: 12, ChannelID: 7, StartAt: 3000}, // Kagami の外で作った予約
	}
	if err := srv.matchOwners(recs, reserves); err != nil {
		t.Fatal(err)
	}
	m := e.store.RecordedMeta(a.ID)
	if m.Owners["1"] != a.ID || m.Owners["2"] != b.ID || len(m.Owners) != 2 {
		t.Fatalf("予約した人・ルールを作った人: %+v", m.Owners)
	}
}
