package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

func TestEncodingSettings(t *testing.T) {
	transcoder := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/encoding" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(activeEncoding{Settings: store.DefaultEncoding(), HWAccel: "vaapi"})
	}))
	defer transcoder.Close()
	u, _ := url.Parse(transcoder.URL)
	srv := &Server{cfg: Config{TranscoderURL: u, Logger: slog.New(slog.DiscardHandler)}, store: newTestStore(t), client: http.DefaultClient}

	e := store.DefaultEncoding()
	e.Live.Preset = "fast"
	b, _ := json.Marshal(e)
	w := httptest.NewRecorder()
	srv.updateEncoding(w, httptest.NewRequest(http.MethodPut, "/api/kagami/encoding", strings.NewReader(string(b))))
	if w.Code != http.StatusOK {
		t.Fatalf("保存する: %d %s", w.Code, w.Body)
	}
	var body struct {
		Saved  store.Encoding  `json:"saved"`
		Active *activeEncoding `json:"active"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	// 保存した設定と、transcoder が使っている設定（再起動するまで前のまま）を返す
	if body.Saved.Live.Preset != "fast" || body.Active == nil || body.Active.Settings.Live.Preset != "veryfast" || body.Active.HWAccel != "vaapi" {
		t.Fatalf("保存した設定といま使っている設定: %+v", body)
	}

	// transcoder が起動したときに読む設定
	w = httptest.NewRecorder()
	srv.internalEncoding(w, httptest.NewRequest(http.MethodGet, "/internal/encoding", nil))
	var internal store.Encoding
	if err := json.Unmarshal(w.Body.Bytes(), &internal); err != nil || internal.Live.Preset != "fast" {
		t.Fatalf("transcoder に渡す設定: %v %+v", err, internal)
	}

	e.Archive.CRF = 99
	b, _ = json.Marshal(e)
	w = httptest.NewRecorder()
	srv.updateEncoding(w, httptest.NewRequest(http.MethodPut, "/api/kagami/encoding", strings.NewReader(string(b))))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("正しくない設定は断る: %d", w.Code)
	}
	if b, _ := io.ReadAll(w.Body); !strings.Contains(string(b), "CRF") {
		t.Fatalf("理由を返す: %s", b)
	}
}
