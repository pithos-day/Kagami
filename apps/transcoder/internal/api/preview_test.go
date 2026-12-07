package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
	"github.com/pithos-day/kagami/apps/transcoder/internal/storyboard"
)

type fakePreviewer struct {
	key string
	at  time.Time
}

func (f *fakePreviewer) Recorded(_ context.Context, id int64, position float64) ([]byte, error) {
	if id == 1 && position == 30 {
		return []byte("jpeg"), nil
	}
	return nil, media.ErrNoPreview
}

func (f *fakePreviewer) Live(_ context.Context, key string, at time.Time) ([]byte, error) {
	f.key, f.at = key, at
	return []byte("jpeg"), nil
}

func TestPreviewHandler(t *testing.T) {
	f := &fakePreviewer{}
	h := NewPreviewHandler(f, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	if w := get("/api/play/preview/recorded/1?position=30"); w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("録画の画像: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	if w := get("/api/play/preview/recorded/1?position=40"); w.Code != http.StatusNotFound {
		t.Fatalf("画像がない位置は 404: %d", w.Code)
	}
	for _, path := range []string{
		"/api/play/preview/recorded/0?position=1",
		"/api/play/preview/recorded/1?position=-1",
		"/api/play/preview/recorded/1",
		"/api/play/preview/live/1?at=1&quality=720p&audio=left",
		"/api/play/preview/live/1?quality=720p",
	} {
		if w := get(path); w.Code != http.StatusBadRequest {
			t.Fatalf("%s は 400: %d", path, w.Code)
		}
	}
	if w := get("/api/play/preview/live/101?at=1700000000000&quality=720p&audio=sub"); w.Code != http.StatusOK {
		t.Fatalf("ライブの画像: %d", w.Code)
	}
	if f.key != "live:101:720p:sub" || f.at.UnixMilli() != 1700000000000 {
		t.Fatalf("タイムシフトのキーと時刻: %s %v", f.key, f.at)
	}
}

type fakeStoryboards struct{ sheet string }

func (f *fakeStoryboards) Get(_ context.Context, id int64) (storyboard.State, *storyboard.Manifest) {
	if id == 1 {
		return storyboard.Ready, &storyboard.Manifest{Step: 2, Count: 15, Sheets: 1, Columns: 10, Rows: 10, Width: 192, Height: 108}
	}
	return storyboard.Pending, nil
}

func (f *fakeStoryboards) Ready(id int64) (*storyboard.Manifest, bool) {
	_, m := f.Get(context.Background(), id)
	return m, m != nil
}

func (f *fakeStoryboards) Sheet(id int64, n int) (string, bool) { return f.sheet, id == 1 && n == 0 }

func TestStoryboardHandler(t *testing.T) {
	sheet := filepath.Join(t.TempDir(), "0.jpg")
	if err := os.WriteFile(sheet, []byte("jpeg"), 0o644); err != nil {
		t.Fatal(err)
	}
	get := func(h http.Handler, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	h := NewPreviewHandler(&fakePreviewer{}, &fakeStoryboards{sheet: sheet}, slog.New(slog.DiscardHandler))
	for path, want := range map[string]string{
		"/api/play/preview/recorded/1/storyboard": `{"state":"ready","step":2,"count":15,"sheets":1,"columns":10,"rows":10,"width":192,"height":108}`,
		"/api/play/preview/recorded/2/storyboard": `{"state":"pending"}`,
		// peek は作り始めない
		"/api/play/preview/recorded/1/storyboard?peek=1": `{"state":"ready","step":2,"count":15,"sheets":1,"columns":10,"rows":10,"width":192,"height":108}`,
		"/api/play/preview/recorded/2/storyboard?peek=1": `{"state":"unavailable"}`,
	} {
		w := get(h, path)
		if got := strings.TrimSpace(w.Body.String()); w.Code != http.StatusOK || got != want {
			t.Errorf("%s: %d %s", path, w.Code, got)
		}
	}
	if w := get(h, "/api/play/preview/recorded/1/storyboard/0"); w.Code != http.StatusOK || w.Body.String() != "jpeg" || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("スプライト画像: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	for _, path := range []string{"/api/play/preview/recorded/1/storyboard/1", "/api/play/preview/recorded/1/storyboard/x"} {
		if w := get(h, path); w.Code != http.StatusNotFound {
			t.Errorf("%s は 404: %d", path, w.Code)
		}
	}
	// スプライト画像を使わないときは、1 枚ずつの画像を使ってもらう
	off := NewPreviewHandler(&fakePreviewer{}, nil, slog.New(slog.DiscardHandler))
	if got := strings.TrimSpace(get(off, "/api/play/preview/recorded/1/storyboard").Body.String()); got != `{"state":"unavailable"}` {
		t.Fatalf("使わないとき: %s", got)
	}
}
