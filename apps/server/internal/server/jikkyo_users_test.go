package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestJikkyoUsers(t *testing.T) {
	var reads atomic.Int32
	nico := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		if r.Header.Get("X-Frontend-Id") == "" {
			t.Errorf("X-Frontend-Id を付ける")
		}
		switch r.URL.Path {
		case "/v1/users/123":
			io.WriteString(w, `{"meta":{"status":200},"data":{"user":{"id":123,"nickname":"たろう","icons":{"small":"https://img.example/123.jpg"}}}}`)
		case "/v1/users/456":
			io.WriteString(w, `{"meta":{"status":200},"data":{"user":{"id":456,"nickname":"はなこ","icons":{"small":"http://img.example/456.jpg"}}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer nico.Close()
	nicoURL, _ := url.Parse(nico.URL)
	srv := &Server{
		cfg:    Config{NicoAPIURL: nicoURL, Logger: slog.New(slog.DiscardHandler)},
		client: &http.Client{Timeout: 5 * time.Second},
	}
	get := func(ids string) (int, map[string]nicoUser) {
		rec := httptest.NewRecorder()
		srv.jikkyoUsers(rec, httptest.NewRequest("GET", "/api/kagami/jikkyo/users?ids="+ids, nil))
		var body struct {
			Users map[string]nicoUser `json:"users"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return rec.Code, body.Users
	}

	code, users := get("123,456,789,123")
	if code != http.StatusOK || len(users) != 2 {
		t.Fatalf("引けたユーザーだけ返す: %d %+v", code, users)
	}
	if users["123"] != (nicoUser{Name: "たろう", Icon: "https://img.example/123.jpg"}) {
		t.Fatalf("名前とアイコン: %+v", users["123"])
	}
	if users["456"].Icon != "" {
		t.Fatalf("https でないアイコンは使わない: %+v", users["456"])
	}
	if n := reads.Load(); n != 3 {
		t.Fatalf("同じ ID は 1 度だけ引く: %d 回", n)
	}

	get("123,789")
	if n := reads.Load(); n != 3 {
		t.Fatalf("引けなかった人も含めて使い回す: %d 回", n)
	}

	if code, _ := get("123,a:xyz"); code != http.StatusBadRequest {
		t.Fatalf("数字でない ID は断る: %d", code)
	}
	if code, _ := get("../users"); code != http.StatusBadRequest {
		t.Fatalf("パスになるものは断る: %d", code)
	}
	ids := make([]string, maxNicoUsers+1)
	for i := range ids {
		ids[i] = strconv.Itoa(1000 + i)
	}
	many := strings.Join(ids, ",")
	if code, _ := get(many); code != http.StatusBadRequest {
		t.Fatalf("多すぎる ID は断る: %d", code)
	}
}
