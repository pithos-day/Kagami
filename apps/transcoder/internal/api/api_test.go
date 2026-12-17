package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pithos-day/kagami/apps/transcoder/internal/datacast"
	"github.com/pithos-day/kagami/apps/transcoder/internal/encoding"
	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
	"github.com/pithos-day/kagami/apps/transcoder/internal/session"
)

type fakeSessions struct {
	dir     string
	hub     *datacast.Hub
	created []media.Source
	quality string
	viewer  string
}

func (f *fakeSessions) Create(src media.Source, q media.Quality, viewer string) string {
	f.created = append(f.created, src)
	f.quality = q.Name
	f.viewer = viewer
	return "abc"
}

func (f *fakeSessions) List() []session.Info {
	return []session.Info{{Viewer: f.viewer, Quality: f.quality}}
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

func (f *fakeSessions) LiveKey(id string) (string, bool, error) {
	if id == "live" {
		return "live:1:720p:main", true, nil
	}
	if id != "abc" {
		return "", false, session.ErrNotFound
	}
	return "", false, nil
}

func (f *fakeSessions) Datacast(id string) (*datacast.Hub, error) {
	switch id {
	case "live":
		return f.hub, nil
	case "abc":
		return nil, nil
	}
	return nil, session.ErrNotFound
}

func (f *fakeSessions) Delete(id string) error {
	if id != "abc" {
		return session.ErrNotFound
	}
	return nil
}

func setup(t *testing.T) (*fakeSessions, http.Handler) {
	f := &fakeSessions{dir: t.TempDir(), hub: datacast.NewHub()}
	return f, NewHandler(f, media.QualitiesFor(encoding.Defaults()), func(context.Context, int64) (media.Tuners, error) { return media.Tuners{Total: 1, Free: 1}, nil }, fakeTimeshift{dir: f.dir}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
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

func TestViewerAndList(t *testing.T) {
	f, h := setup(t)
	req := httptest.NewRequest("POST", "/api/play/sessions", strings.NewReader(`{"source":{"kind":"live","channelId":1}}`))
	req.Header.Set(ViewerHeader, "alice")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated || f.viewer != "alice" {
		t.Fatalf("視聴者の名前をセッションに渡す: %d %q", rec.Code, f.viewer)
	}
	rec = do(h, "GET", "/api/play/sessions", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"viewer":"alice"`) {
		t.Fatalf("一覧に視聴者を含める: %d %s", rec.Code, rec.Body)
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

	rec := do(h, "GET", "/api/play/sessions/abc/hls/index.m3u8", "")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/vnd.apple.mpegurl" {
		t.Fatalf("プレイリストを HLS の Content-Type で返す: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	_ = os.WriteFile(filepath.Join(f.dir, "seg000002.ts"), []byte("x"), 0o644)
	if rec := do(h, "GET", "/api/play/sessions/abc/hls/seg000002.ts", ""); rec.Code != 200 || rec.Header().Get("Content-Type") != "video/mp2t" {
		t.Fatalf("TS セグメントを返す: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, path := range []string{
		"/api/play/sessions/abc/hls/other.txt",
		"/api/play/sessions/abc/hls/seg000001.m4s",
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

type fakeTimeshift struct{ dir string }

func (f fakeTimeshift) Playlist(key string, _ bool) ([]byte, bool) {
	return []byte("#EXTM3U\n# " + key + "\n"), true
}

func (f fakeTimeshift) SegmentPath(key, name string) (string, bool) {
	if name != "7.ts" {
		return "", false
	}
	return filepath.Join(f.dir, "archived.ts"), true
}

func TestLiveIsServedFromTimeshift(t *testing.T) {
	f, h := setup(t)
	if err := os.WriteFile(filepath.Join(f.dir, "archived.ts"), []byte("ts"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/play/sessions/live/hls/index.m3u8", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "live:1:720p:main") {
		t.Fatalf("ライブのプレイリストはタイムシフトから: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/play/sessions/live/hls/7.ts", nil))
	if rec.Code != 200 || rec.Body.String() != "ts" {
		t.Fatalf("セグメント: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/play/sessions/live/hls/8.ts", nil))
	if rec.Code != 404 {
		t.Fatalf("消えたセグメントは 404: %d", rec.Code)
	}
}

func TestDatacastStreamsUntilHubCloses(t *testing.T) {
	f, h := setup(t)
	srv := httptest.NewServer(h)
	defer srv.Close()
	res, err := http.Get(srv.URL + "/api/play/sessions/live/datacast")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("status %d %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	// 受け手が加わってから流す（ヘッダーが届いた時点で加わっている）
	pat := make([]byte, 188)
	pat[0] = 0x47
	pat[3] = 0x10
	w := f.hub.Writer()
	_, _ = w.Write(pat)
	got := make([]byte, 188)
	if _, err := io.ReadFull(res.Body, got); err != nil || got[0] != 0x47 {
		t.Fatalf("パケットが届かない: %v", err)
	}
	f.hub.Close()
	if rest, err := io.ReadAll(res.Body); err != nil || len(rest) != 0 {
		t.Fatalf("配り先が閉じたら終わる: %d %v", len(rest), err)
	}
}

func TestDatacastNotForRecorded(t *testing.T) {
	_, h := setup(t)
	if rec := do(h, http.MethodGet, "/api/play/sessions/abc/datacast", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("録画: %d", rec.Code)
	}
	if rec := do(h, http.MethodGet, "/api/play/sessions/none/datacast", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("ないセッション: %d", rec.Code)
	}
}
