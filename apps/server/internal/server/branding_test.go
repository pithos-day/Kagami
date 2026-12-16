package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBranding(t *testing.T) {
	srv := &Server{}
	rec := httptest.NewRecorder()
	srv.branding(rec, httptest.NewRequest("GET", "/api/kagami/branding", nil))
	if !strings.Contains(rec.Body.String(), `"name":"Kagami"`) || !strings.Contains(rec.Body.String(), `"customIcon":false`) {
		t.Fatalf("設定がなければ Kagami: %s", rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"about":true`) {
		t.Fatalf("設定がなければ「このアプリについて」を出す: %s", rec.Body)
	}
	rec = httptest.NewRecorder()
	srv.brandingIcon(rec, httptest.NewRequest("GET", "/api/kagami/branding/icon", nil))
	if rec.Code != 404 {
		t.Fatalf("アイコンの設定がなければ 404: %d", rec.Code)
	}

	icon := filepath.Join(t.TempDir(), "icon.svg")
	os.WriteFile(icon, []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), 0o644)
	srv = &Server{cfg: Config{AppName: "うちのテレビ", AppIcon: icon, HideAbout: true}}
	rec = httptest.NewRecorder()
	srv.branding(rec, httptest.NewRequest("GET", "/api/kagami/branding", nil))
	if !strings.Contains(rec.Body.String(), `"name":"うちのテレビ"`) || !strings.Contains(rec.Body.String(), `"customIcon":true`) || !strings.Contains(rec.Body.String(), `"about":false`) {
		t.Fatalf("設定した名前とアイコン: %s", rec.Body)
	}
	rec = httptest.NewRecorder()
	srv.brandingIcon(rec, httptest.NewRequest("GET", "/api/kagami/branding/icon", nil))
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("設定したアイコンを返す: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
}

// HTML が最初に読む URL でも差し替えたアイコンを返す（設定がなければ 404 で、proxy が同梱のアイコンに回す）
func TestBrandingIconAtFaviconPaths(t *testing.T) {
	icon := filepath.Join(t.TempDir(), "icon.png")
	os.WriteFile(icon, []byte("\x89PNG\r\n\x1a\n"), 0o644)
	unset := newEnv(t)
	set := newEnvWith(t, func(cfg *Config) { cfg.AppIcon = icon })
	for _, path := range []string{"/favicon.svg", "/apple-touch-icon.png"} {
		res, err := http.Get(unset.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 404 {
			t.Fatalf("%s: アイコンの設定がなければ 404: %d", path, res.StatusCode)
		}

		res, err = http.Get(set.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" {
			t.Fatalf("%s: ログインなしで設定したアイコンを返す: %d %s", path, res.StatusCode, res.Header.Get("Content-Type"))
		}
	}
}
