package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

func storageServer(t *testing.T, now time.Time) (*Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	deleted := []string{}
	start := now.Add(time.Minute).UnixMilli()
	later := now.Add(time.Hour).UnixMilli()
	epg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == "DELETE":
			deleted = append(deleted, r.URL.Path)
		case r.URL.Path == "/api/recorded":
			// 古い順に 1（保護）・2・3（録画中）・4。どれも 100 バイト
			io.WriteString(w, `{"total":4,"records":[
				{"id":4,"name":"d","startAt":40,"videoFiles":[{"size":100}]},
				{"id":3,"name":"c","startAt":30,"isRecording":true,"videoFiles":[{"size":100}]},
				{"id":2,"name":"b","startAt":20,"videoFiles":[{"size":60},{"size":40}]},
				{"id":1,"name":"a","startAt":10,"isProtected":true,"videoFiles":[{"size":100}]}]}`)
		case r.URL.Path == "/api/reserves":
			io.WriteString(w, `{"reserves":[
				{"id":7,"name":"もうすぐ","startAt":`+itoa(int(start))+`},
				{"id":8,"ruleId":1,"name":"ルールで","startAt":`+itoa(int(start))+`},
				{"id":9,"name":"まだ先","startAt":`+itoa(int(later))+`}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(epg.Close)
	s, err := store.Open(filepath.Join(t.TempDir(), "kagami.json"))
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(epg.URL)
	srv := &Server{cfg: Config{EPGStationURL: u, Logger: slog.New(slog.DiscardHandler)}, store: s, client: http.DefaultClient}
	return srv, &deleted
}

func TestStorageLimitBlock(t *testing.T) {
	now := time.Now()
	srv, deleted := storageServer(t, now)
	ctx := context.Background()

	// 上限に収まっていれば何もしない
	srv.store.SetStorageLimit(store.StorageLimit{Bytes: 400, Action: store.LimitBlock})
	if err := srv.enforceStorageLimit(ctx, now); err != nil || len(*deleted) != 0 {
		t.Fatalf("上限内: %v %v", err, *deleted)
	}
	if srv.reserveBlocked(ctx) != "" {
		t.Fatal("上限内なら予約できる")
	}

	srv.store.SetStorageLimit(store.StorageLimit{Bytes: 300, Action: store.LimitBlock})
	srv.forgetUsage()
	if err := srv.enforceStorageLimit(ctx, now); err != nil {
		t.Fatal(err)
	}
	if strings.Join(*deleted, ",") != "/api/reserves/7,/api/reserves/8" {
		t.Fatalf("もうすぐ始まる予約だけ止める: %v", *deleted)
	}
	events := srv.store.StorageEvents()
	if len(events) != 2 || events[0].Kind != store.StorageEventSkipped || events[1].Kind != store.StorageEventCanceled {
		t.Fatalf("止めた予約を記録する: %+v", events)
	}
	if srv.reserveBlocked(ctx) == "" {
		t.Fatal("上限を超えていたら新しい予約を断る")
	}
}

func TestStorageLimitRemove(t *testing.T) {
	now := time.Now()
	srv, deleted := storageServer(t, now)
	srv.store.SetStorageLimit(store.StorageLimit{Bytes: 250, Action: store.LimitRemove})
	if err := srv.enforceStorageLimit(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	// 保護された 1 と録画中の 3 は残し、古い順に 2・4 を消して 200 に収める
	if strings.Join(*deleted, ",") != "/api/recorded/2,/api/recorded/4" {
		t.Fatalf("古い録画から消す: %v", *deleted)
	}
	if srv.reserveBlocked(context.Background()) != "" {
		t.Fatal("remove のときは予約を断らない")
	}
}

func TestStorageLimitWarn(t *testing.T) {
	now := time.Now()
	srv, deleted := storageServer(t, now)
	srv.store.SetStorageLimit(store.StorageLimit{Bytes: 1, Action: store.LimitWarn})
	if err := srv.enforceStorageLimit(context.Background(), now); err != nil || len(*deleted) != 0 {
		t.Fatalf("warn は何も消さない: %v %v", err, *deleted)
	}
}
