package archive

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// fakeUploadEPGStation は mp4 の登録を受ける EPGStation の代わり。statuses の順に答え、尽きたら 200 を返す
type fakeUploadEPGStation struct {
	mu       sync.Mutex
	statuses []int
	// registerOnFailure なら、失敗を返しても mp4 は登録する（応答を待つ間に切れたときの代わり）
	registerOnFailure bool
	uploads           int
	registered        []map[string]any
}

func newUploadManager(t *testing.T, f *fakeUploadEPGStation) *Manager {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]any{"recorded": []string{"recorded"}})
	})
	mux.HandleFunc("GET /api/recorded/{id}", func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		writeJSON(w, 200, map[string]any{"videoFiles": f.registered})
	})
	mux.HandleFunc("POST /api/videos/upload", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.uploads++
		status := 200
		if len(f.statuses) > 0 {
			status, f.statuses = f.statuses[0], f.statuses[1:]
		}
		if status == 200 || f.registerOnFailure {
			f.registered = append(f.registered, map[string]any{"id": 100 + len(f.registered), "name": ViewName, "type": "encoded"})
		}
		w.WriteHeader(status)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &Manager{
		epgStationURL:    srv.URL,
		logger:           slog.New(slog.DiscardHandler),
		now:              time.Now,
		jobs:             map[int64]*job{},
		uploadRetryFirst: time.Millisecond,
		uploadRetryMax:   time.Millisecond,
	}
}

func uploadFile(t *testing.T) string {
	path := filepath.Join(t.TempDir(), "video.mp4")
	if err := os.WriteFile(path, []byte("mp4"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUploadRetriesUntilEPGStationRecovers(t *testing.T) {
	f := &fakeUploadEPGStation{statuses: []int{500, 503}}
	m := newUploadManager(t, f)
	if err := m.uploadWithRetry(context.Background(), Request{RecordedID: 1, FileName: "a.mp4"}, uploadFile(t)); err != nil {
		t.Fatal(err)
	}
	if f.uploads != 3 || len(f.registered) != 1 {
		t.Fatalf("登録した回数: %d、登録された mp4: %v", f.uploads, f.registered)
	}
}

func TestUploadDoesNotRetryRejected(t *testing.T) {
	f := &fakeUploadEPGStation{statuses: []int{400}}
	m := newUploadManager(t, f)
	if err := m.uploadWithRetry(context.Background(), Request{RecordedID: 1, FileName: "a.mp4"}, uploadFile(t)); err == nil {
		t.Fatal("断られたのに成功した")
	}
	if f.uploads != 1 {
		t.Fatalf("断られたあともリトライした: %d 回", f.uploads)
	}
}

func TestUploadStopsWhenFailedUploadWasRegistered(t *testing.T) {
	f := &fakeUploadEPGStation{statuses: []int{500}, registerOnFailure: true}
	m := newUploadManager(t, f)
	if err := m.uploadWithRetry(context.Background(), Request{RecordedID: 1, FileName: "a.mp4"}, uploadFile(t)); err != nil {
		t.Fatal(err)
	}
	if f.uploads != 1 || len(f.registered) != 1 {
		t.Fatalf("登録できていたのにもう一度登録した: %d 回、%v", f.uploads, f.registered)
	}
}

func TestUploadStopsOnCancel(t *testing.T) {
	f := &fakeUploadEPGStation{statuses: []int{500, 500, 500, 500, 500, 500, 500, 500}}
	m := newUploadManager(t, f)
	m.uploadRetryFirst, m.uploadRetryMax = time.Hour, time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	path := uploadFile(t)
	done := make(chan error, 1)
	go func() { done <- m.uploadWithRetry(ctx, Request{RecordedID: 1, FileName: "a.mp4"}, path) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("止めたのに成功した")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("止めても待ち続けた")
	}
}
