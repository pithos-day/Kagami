package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

// TestCleanupRecorded は EPGStation で消された録画（404）の記録とコメントを、実況の設定がなくても全部消すことを確かめる
func TestCleanupRecorded(t *testing.T) {
	// 1: store の記録とコメントがある・消えた。2: コメントだけある・消えた。3: 録画中に決めた実況だけある・消えた。
	// 4: store の記録とコメントがある・まだある。5: store の記録がある・EPGStation が失敗する
	status := map[string]int{"/api/recorded/1": 404, "/api/recorded/2": 404, "/api/recorded/3": 404, "/api/recorded/5": 500}
	epg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if code, ok := status[r.URL.Path]; ok {
			w.WriteHeader(code)
			return
		}
		w.Write([]byte(`{}`))
	}))
	t.Cleanup(epg.Close)
	epgURL, _ := url.Parse(epg.URL)

	s := newTestStore(t)
	u, _ := s.Setup("alice", "password1")
	for _, id := range []int64{1, 4, 5} {
		if err := s.SetFavorite(id, u.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	// JikkyoURL がない（実況のループが動かない）設定でも片付ける
	srv := &Server{store: s, client: &http.Client{Timeout: 10 * time.Second}, cfg: Config{EPGStationURL: epgURL, CommentsDir: dir, Logger: slog.New(slog.DiscardHandler)}}
	for _, name := range []string{"1.json", "2.json", "3.pending.json", "4.json", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(`{}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := srv.cleanupRecorded(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"1.json", "2.json", "3.pending.json"} {
		if exists(filepath.Join(dir, name)) {
			t.Errorf("消えた録画のコメントは消す: %s", name)
		}
	}
	for _, name := range []string{"4.json", "notes.txt"} {
		if !exists(filepath.Join(dir, name)) {
			t.Errorf("まだある録画のコメントとほかのファイルは残す: %s", name)
		}
	}
	favs := s.RecordedMeta(u.ID).Favorites
	if _, ok := favs["1"]; ok {
		t.Errorf("消えた録画の記録は消す: %+v", favs)
	}
	if _, ok := favs["4"]; !ok {
		t.Errorf("まだある録画の記録は残す: %+v", favs)
	}
	if _, ok := favs["5"]; !ok {
		t.Errorf("EPGStation が 404 以外で失敗した録画の記録は残す: %+v", favs)
	}
}

// TestRunEveryWarn は、動いている間の失敗はログに出し、止めた（ctx が終わった）あとの失敗は出さないことを確かめる
func TestRunEveryWarn(t *testing.T) {
	var logs lockedBuffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	ctx, cancel := context.WithCancel(t.Context())
	n := 0
	runEvery(ctx, logger, time.Hour, func(warn func(string, error)) {
		n++
		warn("成功", nil)
		warn("動いている間の失敗", errors.New("boom"))
		cancel()
		warn("止めたあとの失敗", context.Canceled)
	})
	if n != 1 {
		t.Fatalf("止めたら次を呼ばない: %d", n)
	}
	got := logs.String()
	if !strings.Contains(got, "動いている間の失敗") || !strings.Contains(got, "boom") {
		t.Errorf("動いている間の失敗は出す: %s", got)
	}
	if strings.Contains(got, "成功") || strings.Contains(got, "止めたあとの失敗") {
		t.Errorf("成功と止めたあとの失敗は出さない: %s", got)
	}
}
