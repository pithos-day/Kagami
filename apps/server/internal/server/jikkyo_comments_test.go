package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
)

// 3:30〜4:30 のコメント。4 時でスレッドが替わり、新しいスレッドは放送中
func TestJikkyoComments(t *testing.T) {
	var reads atomic.Int32
	nx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/channels/jk5/threads":
			io.WriteString(w, `[{"id":3,"start_at":"2026-11-06T04:00:00","end_at":"2026-11-07T04:00:00"},{"id":2,"start_at":"2026-11-05T04:00:00","end_at":"2026-11-06T04:00:00"},{"id":1,"start_at":"2026-11-04T04:00:00","end_at":"2026-11-05T04:00:00"}]`)
		case "/api/v1/threads/1":
			reads.Add(1)
			io.WriteString(w, `{"comments":[{"no":1,"date":"2026-11-05T03:29:59+09:00","mail":"184","content":"前"},{"no":2,"date":"2026-11-05T03:45:00.5+09:00","mail":"184 ue","content":"前半","user_id":"nicolive:a:xyz","premium":true}]}`)
		case "/api/v1/threads/2":
			reads.Add(1)
			io.WriteString(w, `{"comments":[{"no":1,"date":"2026-11-05T04:10:00+09:00","mail":"184","content":"後半"},{"no":2,"date":"2026-11-05T04:30:00+09:00","content":"あと"}]}`)
		default:
			t.Errorf("読まなくてよいものを読んだ: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer nx.Close()
	nxURL, _ := url.Parse(nx.URL)
	srv := &Server{
		cfg:    Config{JikkyoURL: nxURL, Logger: slog.New(slog.DiscardHandler)},
		client: &http.Client{Timeout: 5 * time.Second},
	}
	get := func(query string) (int, []liveComment) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/kagami/jikkyo/jk5/comments?"+query, nil)
		req.SetPathValue("id", "jk5")
		srv.jikkyoComments(rec, req)
		var body struct {
			Comments []liveComment `json:"comments"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return rec.Code, body.Comments
	}
	from, to := ms("2026-11-05T03:30:00+09:00"), ms("2026-11-05T04:30:00+09:00")

	code, comments := get("from=" + from + "&to=" + to)
	if code != http.StatusOK || len(comments) != 2 {
		t.Fatalf("2 つのスレッドから範囲の中だけ集める: %d %+v", code, comments)
	}
	if comments[0].Text != "前半" || comments[0].Thread != 1 || comments[0].No != 2 || comments[1].Text != "後半" || comments[1].Thread != 2 {
		t.Fatalf("時刻順で、スレッドとコメント番号が付く: %+v", comments)
	}
	if comments[0].UserID != "nicolive:a:xyz" || !comments[0].Premium || comments[1].UserID != "" || comments[1].Premium {
		t.Fatalf("ユーザー ID とプレミアム会員かが付く: %+v", comments)
	}
	if comments[0].At != time.Date(2026, 11, 5, 3, 45, 0, 500_000_000, jst).UnixMilli() {
		t.Fatalf("ミリ秒まで: %d", comments[0].At)
	}

	get("from=" + from + "&to=" + to)
	if n := reads.Load(); n != 2 {
		t.Fatalf("続けて取ったらスレッドを使い回す: %d 回読んだ", n)
	}

	if code, _ := get("from=" + to + "&to=" + from); code != http.StatusBadRequest {
		t.Fatalf("逆の範囲は断る: %d", code)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/kagami/jikkyo/x/comments?from=1&to=2", nil)
	req.SetPathValue("id", "../x")
	srv.jikkyoComments(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("実況チャンネルの形でなければ断る: %d", rec.Code)
	}
}
