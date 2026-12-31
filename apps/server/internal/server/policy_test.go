package server

import (
	"testing"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

func TestEPGAccess(t *testing.T) {
	admin := store.User{Role: store.Admin}
	member := store.User{Role: store.Member}
	cases := []struct {
		method, path  string
		member, admin bool
		found         bool
	}{
		{"GET", "/api/schedules", true, true, true},
		{"POST", "/api/schedules/search", true, true, true},
		{"POST", "/api/reserves", true, true, true},
		{"GET", "/api/videos/12", true, true, true},
		{"DELETE", "/api/reserves/5", true, true, true},
		{"DELETE", "/api/reserves/5/skip", false, true, true},
		// int64 に収まらない ID は、ID で確かめられないので通さない
		{"DELETE", "/api/reserves/99999999999999999999", false, false, false},
		{"GET", "/api/videos/99999999999999999999", false, false, false},
		{"DELETE", "/api/reserves/5/overlap", false, true, true},
		{"DELETE", "/api/recorded/5", false, true, true},
		{"PUT", "/api/recorded/5/protect", false, true, true},
		{"PUT", "/api/recorded/5/unprotect", false, true, true},
		{"GET", "/api/rules", false, true, true},
		{"PUT", "/api/rules/3/enable", false, true, true},
		// 許可リストにないもの
		{"GET", "/api/streams", false, false, false},
		{"DELETE", "/api/streams", false, false, false},
		{"GET", "/api/streams/live/1/hls", false, false, false},
		{"GET", "/api/reserves/../rules", false, false, false},
		{"PUT", "/api/reserves/5", false, false, false},
	}
	for _, c := range cases {
		m, found := epgAccess(c.method, c.path, member)
		a, _ := epgAccess(c.method, c.path, admin)
		if m != c.member || a != c.admin || found != c.found {
			t.Errorf("%s %s: member=%v admin=%v found=%v", c.method, c.path, m, a, found)
		}
	}
}
