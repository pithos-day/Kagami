package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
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
	h := NewPreviewHandler(f, slog.New(slog.NewTextHandler(io.Discard, nil)))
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
