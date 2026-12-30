package server

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

func TestCheckNewReserve(t *testing.T) {
	now := time.UnixMilli(1_800_000_000_000)
	at := func(d time.Duration) int64 { return now.Add(d).UnixMilli() }
	timed := func(name string, channel, start, end int64) string {
		return fmt.Sprintf(`{"timeSpecifiedOption":{"name":%q,"channelId":%d,"startAt":%d,"endAt":%d},"allowEndLack":true}`, name, channel, start, end)
	}
	cases := []struct {
		name, body string
		ok         bool
	}{
		{"番組", `{"programId":5,"allowEndLack":true}`, true},
		{"時刻", timed("野球", 1, at(time.Hour), at(2*time.Hour)), true},
		{"もう始まっている時刻", timed("野球", 1, at(-time.Hour), at(time.Hour)), true},
		{"どちらもない", `{"allowEndLack":true}`, false},
		{"両方", `{"programId":5,` + timed("野球", 1, at(0), at(time.Hour))[1:], false},
		{"JSON でない", `x`, false},
		{"名前がない", timed("  ", 1, at(0), at(time.Hour)), false},
		{"名前に改行", timed("a\nb", 1, at(0), at(time.Hour)), false},
		{"名前が長い", timed(strings.Repeat("あ", 201), 1, at(0), at(time.Hour)), false},
		{"チャンネルがない", timed("野球", 0, at(0), at(time.Hour)), false},
		{"終わりが先", timed("野球", 1, at(2*time.Hour), at(time.Hour)), false},
		{"同じ時刻", timed("野球", 1, at(time.Hour), at(time.Hour)), false},
		{"もう終わった", timed("野球", 1, at(-2*time.Hour), at(-time.Hour)), false},
		{"24 時間より長い", timed("野球", 1, at(0), at(25*time.Hour)), false},
	}
	for _, c := range cases {
		r := httptest.NewRequest("POST", "/api/epg/reserves", strings.NewReader(c.body))
		reason, err := checkNewReserve(r, now)
		if err != nil || (reason == "") != c.ok {
			t.Errorf("%s: %q %v", c.name, reason, err)
		}
		// EPGStation に同じ中身を送る
		if b, _ := io.ReadAll(r.Body); string(b) != c.body || r.ContentLength != int64(len(c.body)) {
			t.Errorf("%s: 中身が変わった: %q", c.name, b)
		}
	}
}

func TestCheckCancelReserve(t *testing.T) {
	epg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/reserves/1", "/api/reserves/2":
			writeJSON(w, 200, map[string]any{"id": 1})
		case "/api/reserves/3":
			writeJSON(w, 200, map[string]any{"id": 3, "ruleId": 9})
		default:
			http.NotFound(w, r)
		}
	}))
	defer epg.Close()
	epgURL, _ := url.Parse(epg.URL)
	s := newTestStore(t)
	srv := &Server{cfg: Config{EPGStationURL: epgURL}, store: s, client: http.DefaultClient}
	for id, owner := range map[int64]string{1: "me", 2: "other", 3: "me", 4: "me"} {
		if err := s.SetReserveOwner(id, owner); err != nil {
			t.Fatal(err)
		}
	}
	me := store.User{ID: "me", Role: store.Member}
	for _, c := range []struct {
		name string
		id   int64
		user store.User
		want int
	}{
		{"自分の手動の予約", 1, me, 0},
		{"ほかの人の予約", 2, me, 403},
		{"ID が使い回されたルールの予約", 3, me, 403},
		{"EPGStation にない予約", 4, me, 502},
		{"Kagami の外で入れた予約", 5, me, 403},
		{"管理者はどれでも", 2, store.User{ID: "x", Role: store.Admin}, 0},
	} {
		if code, reason := srv.checkCancelReserve(t.Context(), c.id, c.user); code != c.want {
			t.Errorf("%s: %d %s", c.name, code, reason)
		}
	}
}
