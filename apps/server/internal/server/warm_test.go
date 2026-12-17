package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeTranscoder struct {
	mu       sync.Mutex
	total    int
	free     int
	watching string // 視聴中のチャンネル（GET /api/play/sessions の中身）
	created  []string
	deleted  []string
	failed   bool
	// busyType のチャンネル（busyChannel）を受信できるチューナーには空きがない
	busyChannel string
}

func (f *fakeTranscoder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.URL.Path == "/api/play/tuners" && f.busyChannel != "" && r.URL.Query().Get("channelId") == f.busyChannel:
		io.WriteString(w, `{"total":2,"free":0,"type":"BS"}`)
	case r.URL.Path == "/api/play/tuners":
		io.WriteString(w, `{"total":`+itoa(f.total)+`,"free":`+itoa(f.free)+`}`)
	case r.Method == "GET" && r.URL.Path == "/api/play/sessions":
		io.WriteString(w, `[{"viewer":"u","source":{"kind":"live","channelId":`+f.watching+`}}]`)
	case r.Method == "POST" && r.URL.Path == "/api/play/sessions":
		b, _ := io.ReadAll(r.Body)
		f.created = append(f.created, string(b))
		w.WriteHeader(201)
		io.WriteString(w, `{"sessionId":"s`+itoa(len(f.created))+`"}`)
	case strings.HasSuffix(r.URL.Path, "/heartbeat"):
		if f.failed {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `{"status":"ready"}`)
	case r.Method == "DELETE":
		f.deleted = append(f.deleted, strings.TrimPrefix(r.URL.Path, "/api/play/sessions/"))
		w.WriteHeader(204)
	default:
		http.NotFound(w, r)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func newKeeper(t *testing.T, f *fakeTranscoder, mode string) *homeKeeper {
	t.Helper()
	tr := httptest.NewServer(f)
	epg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"records":[]}`)
	}))
	t.Cleanup(tr.Close)
	t.Cleanup(epg.Close)
	s := newTestStore(t)
	trURL, _ := url.Parse(tr.URL)
	epgURL, _ := url.Parse(epg.URL)
	return newHomeKeeper(Config{EPGStationURL: epgURL, TranscoderURL: trURL, Logger: slog.New(slog.DiscardHandler)}, s, mode)
}

func TestHomeKeeperFollowsHomeChannel(t *testing.T) {
	f := &fakeTranscoder{total: 4, free: 3, watching: "5"}
	k := newKeeper(t, f, WarmAuto)
	now := time.Unix(1000, 0)
	k.now = func() time.Time { return now }
	ctx := context.Background()

	k.step(ctx)
	if len(f.created) != 1 || !strings.Contains(f.created[0], `"channelId":5`) || !strings.Contains(f.created[0], `"ambient":true`) {
		t.Fatalf("視聴中のチャンネルを流す: %v", f.created)
	}
	k.step(ctx)
	if len(f.created) != 1 {
		t.Fatalf("同じチャンネルなら作り直さない: %v", f.created)
	}

	// 見ているチャンネルが変わったら、前のを止めて流し直す
	f.watching = "6"
	k.step(ctx)
	if len(f.created) != 2 || !strings.Contains(f.created[1], `"channelId":6`) || len(f.deleted) != 1 || f.deleted[0] != "s1" {
		t.Fatalf("チャンネルの切り替え: created=%v deleted=%v", f.created, f.deleted)
	}

	// 視聴者に譲って止められたら、しばらく待ってから流し直す
	f.failed = true
	k.step(ctx)
	f.failed = false
	k.step(ctx)
	if len(f.created) != 2 {
		t.Fatalf("すぐには流し直さない: %v", f.created)
	}
	now = now.Add(warmRetry)
	k.step(ctx)
	if len(f.created) != 3 {
		t.Fatalf("待ったあとで流し直す: %v", f.created)
	}

	// ほかのチューナーが全部埋まったら、自分のぶんを空ける
	f.free = 0
	k.step(ctx)
	if k.session != "" {
		t.Fatal("チューナーが足りないときは止める")
	}
}

func TestHomeKeeperNeedsTwoTunersInAuto(t *testing.T) {
	f := &fakeTranscoder{total: 1, free: 1, watching: "5"}
	k := newKeeper(t, f, WarmAuto)
	k.step(context.Background())
	if len(f.created) != 0 {
		t.Fatalf("チューナーが 1 本なら流さない（番組表の取得を止めるため）: %v", f.created)
	}
	k = newKeeper(t, f, WarmOn)
	k.step(context.Background())
	if len(f.created) != 1 {
		t.Fatalf("on なら 1 本でも流す: %v", f.created)
	}
}

// 地上波のチューナーが空いていても、BS のチューナーが埋まっていれば BS のチャンネルは流さない
func TestHomeKeeperCountsTunersOfTheChannelType(t *testing.T) {
	f := &fakeTranscoder{total: 4, free: 2, watching: "5", busyChannel: "5"}
	k := newKeeper(t, f, WarmAuto)
	ctx := context.Background()
	k.step(ctx)
	if len(f.created) != 0 {
		t.Fatalf("受信できるチューナーに空きがないチャンネルは流さない: %v", f.created)
	}
	f.watching = "6"
	k.step(ctx)
	if len(f.created) != 1 || !strings.Contains(f.created[0], `"channelId":6`) {
		t.Fatalf("空きのある放送波のチャンネルは流す: %v", f.created)
	}
}
