package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
)

type fakeWindow struct {
	segs []timeshift.Segment
	dir  string
	key  string
}

func (f *fakeWindow) Window(key string, _, _ time.Time) []timeshift.Segment {
	f.key = key
	return f.segs
}

func (f *fakeWindow) SegmentPath(key, name string) (string, bool) {
	f.key = key
	p := filepath.Join(f.dir, name)
	_, err := os.Stat(p)
	return p, err == nil
}

func TestWindowHandler(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "5.ts"), []byte("ts"), 0o644); err != nil {
		t.Fatal(err)
	}
	start := time.UnixMilli(1_000_000)
	fw := &fakeWindow{dir: dir, segs: []timeshift.Segment{
		{Name: "5.ts", Start: start, Duration: 2},
		{Name: "6.ts", Start: start.Add(10 * time.Second), Duration: 2, Discontinuity: true},
	}}
	// main.go と同じくほかの /api/play の handler と並べて、パターンがぶつからないことも確かめる
	mux := http.NewServeMux()
	mux.Handle("GET /api/play/window/", NewWindowHandler(fw))
	mux.Handle("GET /api/play/preview/", http.NotFoundHandler())
	mux.Handle("/", http.NotFoundHandler())

	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	q := "quality=720p&audio=main&from=900000&to=1080000"

	rec := get("/api/play/window/3?" + q)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `{"at":1000000,"duration":2}`) ||
		!strings.Contains(rec.Body.String(), `"gap":true`) {
		t.Fatalf("segments: %d %s", rec.Code, rec.Body)
	}
	if fw.key == "" {
		t.Fatal("タイムシフトのキーが渡っていない")
	}

	rec = get("/api/play/window/3/index.m3u8?" + q)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "5.ts?audio=main&quality=720p") {
		t.Fatalf("playlist: %d %s", rec.Code, rec.Body)
	}

	if rec = get("/api/play/window/3/5.ts?quality=720p&audio=main"); rec.Code != http.StatusOK || rec.Body.String() != "ts" {
		t.Fatalf("segment: %d %s", rec.Code, rec.Body)
	}
	if rec = get("/api/play/window/3/x.m3u8?quality=720p&audio=main"); rec.Code != http.StatusNotFound {
		t.Fatalf("bad name: %d", rec.Code)
	}
	// 10 分より長い区間と、画質のない指定は断る
	if rec = get("/api/play/window/3?quality=720p&audio=main&from=0&to=700000"); rec.Code != http.StatusBadRequest {
		t.Fatalf("long span: %d", rec.Code)
	}
	if rec = get("/api/play/window/3?audio=main&from=900000&to=1080000"); rec.Code != http.StatusBadRequest {
		t.Fatalf("no quality: %d", rec.Code)
	}
}
