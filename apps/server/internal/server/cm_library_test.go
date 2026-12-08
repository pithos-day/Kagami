package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// TestCMLibraryHarvest は、集めていない録画のうち新しいものから、エンコードした mp4 を 1 本ずつ transcoder に渡すことを確かめる。
// NHK の録画は渡さない
func TestCMLibraryHarvest(t *testing.T) {
	var mu sync.Mutex
	harvested := map[string]bool{"7": true}
	var got []cmHarvestRequest
	backend := http.NewServeMux()
	backend.HandleFunc("GET /api/recorded", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("isHalfWidth") == "" {
			http.Error(w, `{"status":400}`, http.StatusBadRequest)
			return
		}
		// 新しい順。9 は NHK、8 は録画中、7 は集め終えた、6 はゴミ箱、5 は TS だけ、4 を集める
		_, _ = w.Write([]byte(`{"total":7,"records":[
			{"id":9,"channelId":2,"name":"NHK","startAt":9,"videoFiles":[{"id":90,"type":"encoded"}]},
			{"id":8,"channelId":1,"name":"録画中","startAt":8,"isRecording":true,"videoFiles":[{"id":80,"type":"encoded"}]},
			{"id":7,"channelId":1,"name":"集めた","startAt":7,"videoFiles":[{"id":70,"type":"encoded"}]},
			{"id":6,"channelId":1,"name":"ゴミ箱","startAt":6,"videoFiles":[{"id":60,"type":"encoded"}]},
			{"id":5,"channelId":1,"name":"TS","startAt":5,"videoFiles":[{"id":50,"type":"ts"}]},
			{"id":4,"channelId":3269104120,"name":"番組[字]","startAt":4000,"videoFiles":[{"id":40,"type":"ts"},{"id":41,"type":"encoded"}]},
			{"id":3,"channelId":1,"name":"古い","startAt":3,"videoFiles":[{"id":30,"type":"encoded"}]}
		]}`))
	})
	backend.HandleFunc("GET /api/channels", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"id":1,"halfWidthName":"HBC"},{"id":2,"halfWidthName":"NHK総合1・札幌"}]`))
	})
	backend.HandleFunc("GET /cm/library/harvested", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		records := map[string]any{}
		for id := range harvested {
			records[id] = map[string]int{"units": 1}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"records": records})
	})
	backend.HandleFunc("POST /cm/library/harvest", func(w http.ResponseWriter, r *http.Request) {
		var req cmHarvestRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		mu.Lock()
		got = append(got, req)
		harvested[strconv.FormatInt(req.RecordedID, 10)] = true
		mu.Unlock()
		_, _ = w.Write([]byte(`{"units":3,"new":2}`))
	})
	fake := httptest.NewServer(backend)
	t.Cleanup(fake.Close)
	u, _ := url.Parse(fake.URL)
	s := newTestStore(t)
	if err := s.TrashRecorded(6, store.Trashed{}); err != nil {
		t.Fatal(err)
	}
	srv := &Server{cfg: Config{EPGStationURL: u, TranscoderURL: u, Logger: slog.New(slog.DiscardHandler)}, store: s, client: fake.Client()}

	backoff := map[int64]time.Time{}
	now := time.Now()
	for range 3 {
		if err := srv.stepCMLibrary(context.Background(), backoff, now); err != nil {
			t.Fatal(err)
		}
	}
	want := []cmHarvestRequest{
		{RecordedID: 4, VideoFileID: 41, ChannelID: 3269104120, ProgramName: "番組[字]", StartAt: 4000},
		{RecordedID: 3, VideoFileID: 30, ChannelID: 1, ProgramName: "古い", StartAt: 3},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("渡した録画: %+v、%+v のはず", got, want)
	}
}

// TestCMLibraryAdminOnly は、集めた CM を管理者だけが、試験的な機能を有効にしているときだけ使えることを確かめる
func TestCMLibraryAdminOnly(t *testing.T) {
	var verdict string
	backend := http.NewServeMux()
	backend.HandleFunc("GET /cm/library/entries", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"entries":[{"id":"0123456789abcdef"}]}`))
	})
	backend.HandleFunc("PUT /cm/library/entries/0123456789abcdef/verdict", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		verdict = string(b)
		_, _ = w.Write([]byte(`{"id":"0123456789abcdef","verdict":"notCm"}`))
	})
	backend.HandleFunc("GET /cm/library/entries/0123456789abcdef/clip.mp4", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=0-1" {
			http.Error(w, "range", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Range", "bytes 0-1/4")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("mp"))
	})
	fake := httptest.NewServer(backend)
	t.Cleanup(fake.Close)
	u, _ := url.Parse(fake.URL)

	s := newTestStore(t)
	e := &env{t: t, store: s}
	e.srv = httptest.NewServer(New(Config{EPGStationURL: u, TranscoderURL: u, Logger: slog.New(slog.DiscardHandler)}, s))
	t.Cleanup(e.srv.Close)
	admin := e.client()
	if code, body := e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`); code != 200 {
		t.Fatalf("初期設定: %d %s", code, body)
	}
	e.do(admin, "POST", "/api/users", `{"name":"家族","password":"password1"}`)
	member := e.login("家族", "password1")

	if code, _ := e.do(admin, "GET", "/api/kagami/cm-library", ""); code != 404 {
		t.Fatalf("試験的な機能がオフなら断る: %d", code)
	}
	if err := s.SetExperimental(true); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/kagami/cm-library", "/api/kagami/cm-library/0123456789abcdef/video", "/api/kagami/cm-library/0123456789abcdef/thumbnail"} {
		if code, _ := e.do(member, "GET", path, ""); code != 403 {
			t.Errorf("管理者でなければ断る %s: %d", path, code)
		}
	}
	if code, _ := e.do(member, "PUT", "/api/kagami/cm-library/0123456789abcdef/verdict", `{"verdict":"cm"}`); code != 403 {
		t.Errorf("管理者でなければ判定できない: %d", code)
	}
	if code, body := e.do(admin, "GET", "/api/kagami/cm-library", ""); code != 200 || !strings.Contains(body, "0123456789abcdef") {
		t.Errorf("一覧: %d %s", code, body)
	}
	if code, body := e.do(admin, "PUT", "/api/kagami/cm-library/0123456789abcdef/verdict", `{"verdict":"notCm","x":1}`); code != 200 || !strings.Contains(body, "notCm") {
		t.Errorf("判定: %d %s", code, body)
	}
	if verdict != `{"verdict":"notCm"}` {
		t.Errorf("transcoder に渡した判定: %s", verdict)
	}
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/kagami/cm-library/0123456789abcdef/video", nil)
	req.Header.Set("Range", "bytes=0-1")
	req.Header.Set("Origin", e.srv.URL)
	res, err := admin.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 206 || string(b) != "mp" || res.Header.Get("Content-Range") != "bytes 0-1/4" {
		t.Errorf("映像: %d %q %v", res.StatusCode, b, res.Header)
	}
}

// TestCMLibraryBackoff は、集められなかった録画をしばらく飛ばして、ほかの録画を先に集めることを確かめる
func TestCMLibraryBackoff(t *testing.T) {
	var got []int64
	backend := http.NewServeMux()
	backend.HandleFunc("GET /api/recorded", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"total":2,"records":[
			{"id":2,"videoFiles":[{"id":20,"type":"encoded"}]},
			{"id":1,"videoFiles":[{"id":10,"type":"encoded"}]}
		]}`))
	})
	backend.HandleFunc("GET /api/channels", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	})
	backend.HandleFunc("GET /cm/library/harvested", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"records":{}}`))
	})
	backend.HandleFunc("POST /cm/library/harvest", func(w http.ResponseWriter, r *http.Request) {
		var req cmHarvestRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		got = append(got, req.RecordedID)
		http.Error(w, `{"error":"録画中です"}`, http.StatusConflict)
	})
	fake := httptest.NewServer(backend)
	t.Cleanup(fake.Close)
	u, _ := url.Parse(fake.URL)
	srv := &Server{cfg: Config{EPGStationURL: u, TranscoderURL: u, Logger: slog.New(slog.DiscardHandler)}, store: newTestStore(t), client: fake.Client()}
	backoff := map[int64]time.Time{}
	now := time.Now()
	for _, at := range []time.Time{now, now.Add(time.Minute), now.Add(2 * time.Minute), now.Add(cmLibraryBackoff + time.Minute)} {
		_ = srv.stepCMLibrary(context.Background(), backoff, at)
	}
	// 2 → 1 → （どちらも待つ）→ 2
	if want := []int64{2, 1, 2}; !slices.Equal(got, want) {
		t.Errorf("渡した録画: %v、%v のはず", got, want)
	}
}
