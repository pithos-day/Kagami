package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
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
		if !c.ok {
			continue
		}
		// EPGStation に同じ中身を送る
		if b, _ := io.ReadAll(r.Body); !sameJSON(t, string(b), c.body) || r.ContentLength != int64(len(b)) {
			t.Errorf("%s: 中身が変わった: %q", c.name, b)
		}
	}
}

func sameJSON(t *testing.T, a, b string) bool {
	t.Helper()
	var x, y any
	if err := errors.Join(json.Unmarshal([]byte(a), &x), json.Unmarshal([]byte(b), &y)); err != nil {
		t.Fatal(err)
	}
	return reflect.DeepEqual(x, y)
}

func TestNewReserveSendsOnlyCheckedFields(t *testing.T) {
	for _, c := range []struct{ name, body, want string }{
		{"保存先とエンコード", `{"programId":5,"allowEndLack":true,"tags":[1],"saveOption":{"directory":"../../config"},"encodeOption":{"mode1":"H.264","isDeleteOriginalAfterEncode":true}}`,
			`{"programId":5,"allowEndLack":true}`},
		{"大文字と小文字の違うキー", `{"timeSpecifiedOption":{"name":"a","channelId":1,"startAt":9,"endAt":2},"TimeSpecifiedOption":{"startAt":3,"endAt":4}}`,
			`{"timeSpecifiedOption":{"name":"a","channelId":1,"startAt":3,"endAt":4}}`},
	} {
		r := httptest.NewRequest("POST", "/api/epg/reserves", strings.NewReader(c.body))
		if reason, err := checkNewReserve(r, time.UnixMilli(1)); reason != "" || err != nil {
			t.Fatalf("%s: %q %v", c.name, reason, err)
		}
		if b, _ := io.ReadAll(r.Body); !sameJSON(t, string(b), c.want) {
			t.Errorf("%s: %s", c.name, b)
		}
	}
}

// 取り消しを覚えるのは EPGStation が受け付けたときだけで、除外を解除したら忘れる
func TestRememberCanceledReserves(t *testing.T) {
	status := http.StatusOK
	epg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	defer epg.Close()
	epgURL, _ := url.Parse(epg.URL)
	canceled := &CanceledReserves{}
	e := newEnvWith(t, func(c *Config) { c.EPGStationURL, c.CanceledReserves = epgURL, canceled })
	admin := e.client()
	e.do(admin, "POST", "/api/auth/setup", `{"name":"admin","password":"password1"}`)
	for _, c := range []struct {
		name   string
		status int
		path   string
		want   bool
	}{
		{"取り消しに失敗", 500, "/api/epg/reserves/7", false},
		{"取り消した", 200, "/api/epg/reserves/7", true},
		{"もう一度取り消して失敗", 500, "/api/epg/reserves/7", true},
		{"解除に失敗", 500, "/api/epg/reserves/7/skip", true},
		{"別の予約を解除", 200, "/api/epg/reserves/8/skip", true},
		{"解除した", 200, "/api/epg/reserves/7/skip", false},
	} {
		status = c.status
		if code, _ := e.do(admin, "DELETE", c.path, ""); code != c.status || canceled.has(7) != c.want {
			t.Errorf("%s: %d、覚えている %v", c.name, code, canceled.has(7))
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
