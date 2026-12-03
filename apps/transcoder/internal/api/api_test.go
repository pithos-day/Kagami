package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
	"github.com/pithos-day/kagami/apps/transcoder/internal/session"
)

type fakeSessions struct {
	dir     string
	created []media.Source
	quality string
}

func (f *fakeSessions) Create(src media.Source, q media.Quality) string {
	f.created = append(f.created, src)
	f.quality = q.Name
	return "abc"
}

func (f *fakeSessions) Heartbeat(id string) (session.State, error) {
	if id != "abc" {
		return session.State{}, session.ErrNotFound
	}
	return session.State{Status: session.Starting}, nil
}

func (f *fakeSessions) Dir(id string) (string, error) {
	if id != "abc" {
		return "", session.ErrNotFound
	}
	return f.dir, nil
}

func (f *fakeSessions) Delete(id string) error {
	if id != "abc" {
		return session.ErrNotFound
	}
	return nil
}

func setup(t *testing.T) (*fakeSessions, http.Handler) {
	f := &fakeSessions{dir: t.TempDir()}
	return f, NewHandler(f, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func do(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

func TestCreateSession(t *testing.T) {
	f, h := setup(t)
	rec := do(h, "POST", "/api/play/sessions", `{"source":{"kind":"live","channelId":3269004112}}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("201 を返す: %d %s", rec.Code, rec.Body)
	}
	var res map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if res["sessionId"] != "abc" || res["playlistUrl"] != "/api/play/sessions/abc/hls/index.m3u8" || res["status"] != "starting" {
		t.Fatalf("セッション ID・プレイリスト・状態を返す: %v", res)
	}
	if f.quality != media.DefaultQuality || f.created[0].ChannelID != 3269004112 {
		t.Fatalf("画質の既定値と再生元を渡す: %s %+v", f.quality, f.created)
	}
}

func TestCreateSessionRejectsBadInput(t *testing.T) {
	_, h := setup(t)
	for _, body := range []string{
		`{`,
		`{"source":{"kind":"live"}}`,
		`{"source":{"kind":"live","channelId":1},"quality":"4k"}`,
	} {
		if rec := do(h, "POST", "/api/play/sessions", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: 400 を返す: %d", body, rec.Code)
		}
	}
}

func TestHeartbeatAndDelete(t *testing.T) {
	_, h := setup(t)
	if rec := do(h, "POST", "/api/play/sessions/abc/heartbeat", ""); rec.Code != http.StatusOK {
		t.Fatalf("heartbeat は 200: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/play/sessions/zzz/heartbeat", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("ないセッションは 404: %d", rec.Code)
	}
	if rec := do(h, "DELETE", "/api/play/sessions/abc", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("削除は 204: %d", rec.Code)
	}
}

func TestServeHLSFiles(t *testing.T) {
	f, h := setup(t)
	_ = os.WriteFile(filepath.Join(f.dir, "index.m3u8"), []byte("#EXTM3U\n"), 0o644)
	_ = os.WriteFile(filepath.Join(f.dir, "seg000001.m4s"), []byte("x"), 0o644)

	rec := do(h, "GET", "/api/play/sessions/abc/hls/index.m3u8", "")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/vnd.apple.mpegurl" {
		t.Fatalf("プレイリストを HLS の Content-Type で返す: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	_ = os.WriteFile(filepath.Join(f.dir, "seg000002.ts"), []byte("x"), 0o644)
	if rec := do(h, "GET", "/api/play/sessions/abc/hls/seg000002.ts", ""); rec.Code != 200 || rec.Header().Get("Content-Type") != "video/mp2t" {
		t.Fatalf("ライブの TS セグメントを返す: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if rec := do(h, "GET", "/api/play/sessions/abc/hls/seg000001.m4s", ""); rec.Code != 200 {
		t.Fatalf("セグメントを返す: %d", rec.Code)
	}
	for _, path := range []string{
		"/api/play/sessions/abc/hls/other.txt",
		"/api/play/sessions/abc/hls/..%2Fsecret",
		"/api/play/sessions/zzz/hls/index.m3u8",
	} {
		if rec := do(h, "GET", path, ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s: 404 を返す: %d", path, rec.Code)
		}
	}
}

func TestQualities(t *testing.T) {
	_, h := setup(t)
	rec := do(h, "GET", "/api/play/qualities", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"720p"`) {
		t.Fatalf("画質の一覧を返す: %d %s", rec.Code, rec.Body)
	}
}
