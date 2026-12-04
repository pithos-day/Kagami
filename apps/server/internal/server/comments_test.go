package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// 3:30〜4:30 の録画。NX-Jikkyo のスレッドは 4 時で替わるので、2 つのスレッドから集める
func TestRecordingComments(t *testing.T) {
	recording := true
	epg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/recording":
			if !recording {
				io.WriteString(w, `{"records":[]}`)
				return
			}
			io.WriteString(w, `{"records":[{"id":7,"channelId":1,"name":"深夜アニメ[字]","startAt":`+ms("2026-12-05T03:30:00+09:00")+`,"endAt":`+ms("2026-12-05T04:30:00+09:00")+`}]}`)
		case "/api/channels":
			io.WriteString(w, `[{"id":1,"channelType":"GR"}]`)
		case "/api/recorded/7":
			io.WriteString(w, `{}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer epg.Close()
	nx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/channels":
			io.WriteString(w, `[{"id":"jk5","name":"テレビ朝日","program_present":{"title":"深夜アニメ","start_at":"2026-12-05T03:30:00+09:00","end_at":"2026-12-05T04:30:00+09:00"},"program_following":null}]`)
		case "/api/v1/channels/jk5/threads":
			io.WriteString(w, `[{"id":3,"start_at":"2026-12-06T04:00:00","end_at":"2026-12-07T04:00:00"},{"id":2,"start_at":"2026-12-05T04:00:00","end_at":"2026-12-06T04:00:00"},{"id":1,"start_at":"2026-12-04T04:00:00","end_at":"2026-12-05T04:00:00"}]`)
		case "/api/v1/threads/1":
			io.WriteString(w, `{"comments":[{"date":"2026-12-05T03:29:59+09:00","mail":"184","content":"始まる前"},{"date":"2026-12-05T03:45:00.5+09:00","mail":"184 ue","content":"前半"}]}`)
		case "/api/v1/threads/2":
			io.WriteString(w, `{"comments":[{"date":"2026-12-05T04:10:00+09:00","mail":"184","content":"後半"},{"date":"2026-12-05T04:30:00+09:00","mail":"184","content":"終わったあと"}]}`)
		default:
			t.Errorf("読まなくてよいものを読んだ: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer nx.Close()

	epgURL, _ := url.Parse(epg.URL)
	nxURL, _ := url.Parse(nx.URL)
	srv := &Server{
		cfg:    Config{EPGStationURL: epgURL, JikkyoURL: nxURL, CommentsDir: t.TempDir(), Logger: slog.New(slog.DiscardHandler)},
		client: &http.Client{Timeout: 5 * time.Second},
	}
	ctx := context.Background()
	get := func() map[string]any {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/kagami/recorded/7/comments", nil)
		req.SetPathValue("id", "7")
		srv.recordedComments(rec, req)
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return body
	}

	if got := get()["status"]; got != "none" {
		t.Fatalf("最初はない: %v", got)
	}
	if err := srv.stepComments(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := get(); got["status"] != "pending" || got["jikkyoName"] != "テレビ朝日" {
		t.Fatalf("録画中に実況チャンネルを決める: %v", got)
	}

	recording = false
	if err := srv.stepComments(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	got := get()
	b, _ := json.Marshal(got["comments"])
	if got["status"] != "saved" || string(b) != `[{"at":`+ms("2026-12-05T03:45:00.5+09:00")+`,"mail":"184 ue","text":"前半"},{"at":`+ms("2026-12-05T04:10:00+09:00")+`,"mail":"184","text":"後半"}]` {
		t.Fatalf("録画の時間のコメントだけ、4 時をまたいで保存する: %v %s", got["status"], b)
	}

	// 録画を消したら（proxy の DELETE が成功したら）コメントも消す
	req := httptest.NewRequest("DELETE", "/api/recorded/7", nil)
	if err := srv.recordOwner(&http.Response{Request: req, StatusCode: 200, Body: io.NopCloser(strings.NewReader(""))}); err != nil {
		t.Fatal(err)
	}
	if got := get()["status"]; got != "none" {
		t.Fatalf("録画を消したらコメントも消す: %v", got)
	}
}

func ms(s string) string {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	return strconv.FormatInt(t.UnixMilli(), 10)
}
