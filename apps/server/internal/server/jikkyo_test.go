package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestJikkyoChannels(t *testing.T) {
	calls := 0
	nx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/v1/channels" || r.Header.Get("Cookie") != "" {
			t.Errorf("取りに行く先が違う: %s cookie=%q", r.URL.Path, r.Header.Get("Cookie"))
		}
		io.WriteString(w, `[{"id":"jk6","name":"TBSテレビ","program_present":{"title":"ラヴィット！","start_at":"2026-12-04T08:00:00+09:00","end_at":"2026-12-04T09:55:00+09:00","duration":6900},"program_following":null,"threads":[{"id":1,"status":"PAST","jikkyo_force":0,"comments":100},{"id":2,"status":"ACTIVE","jikkyo_force":42,"comments":30}]},{"id":"jk7","name":"テレビ東京","program_present":null,"program_following":null,"threads":[]}]`)
	}))
	defer nx.Close()
	u, _ := url.Parse(nx.URL)
	srv := &Server{cfg: Config{JikkyoURL: u, Logger: slog.New(slog.DiscardHandler)}, client: nx.Client()}

	for range 2 {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/kagami/jikkyo/channels", nil)
		req.Header.Set("Cookie", "kagami_session=secret")
		srv.jikkyoChannels(rec, req)
		body := rec.Body.String()
		if rec.Code != 200 || !strings.Contains(body, `"program_present":{"title":"ラヴィット！"`) {
			t.Fatalf("番組情報を返す: %d %s", rec.Code, body)
		}
		if !strings.Contains(body, `"force":42`) || !strings.Contains(body, `"force":null`) {
			t.Fatalf("実況中のスレッドの勢いを返し、なければ null: %s", body)
		}
		if strings.Contains(body, "threads") {
			t.Fatalf("スレッドの一覧は落とす: %s", body)
		}
	}
	if calls != 1 {
		t.Fatalf("しばらくは使い回す: %d 回取りに行った", calls)
	}
}

func TestJikkyoChannelsUnavailable(t *testing.T) {
	nx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer nx.Close()
	u, _ := url.Parse(nx.URL)
	srv := &Server{cfg: Config{JikkyoURL: u, Logger: slog.New(slog.DiscardHandler)}, client: nx.Client()}
	rec := httptest.NewRecorder()
	srv.jikkyoChannels(rec, httptest.NewRequest("GET", "/api/kagami/jikkyo/channels", nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("NX-Jikkyo が落ちていれば 502: %d", rec.Code)
	}
}
