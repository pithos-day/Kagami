package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"log/slog"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func iconServer(t *testing.T, name string, content []byte) *Server {
	t.Helper()
	if _, err := exec.LookPath(iconConverter); err != nil {
		t.Skipf("%s がない", iconConverter)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	return &Server{cfg: Config{AppIcon: path, Logger: slog.New(slog.DiscardHandler)}}
}

func touchIcon(t *testing.T, srv *Server) image.Image {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.appleTouchIcon(rec, httptest.NewRequest("GET", "/apple-touch-icon.png", nil))
	img, err := png.Decode(rec.Body)
	if err != nil || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("PNG を返す: %v %s", err, rec.Header().Get("Content-Type"))
	}
	if img.Bounds().Dx() != 180 || img.Bounds().Dy() != 180 {
		t.Fatalf("大きさ: %v", img.Bounds())
	}
	return img
}

func near(c color.Color, r, g, b, a uint8) bool {
	x := color.NRGBAModel.Convert(c).(color.NRGBA)
	d := func(p, q uint8) bool { return max(p, q)-min(p, q) < 12 }
	return d(x.R, r) && d(x.G, g) && d(x.B, b) && d(x.A, a)
}

func filled(w, h int, c color.Color) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	return img
}

// 地が透けている SVG は、白い地の中央に余白を取って置く
func TestIconFromTransparentSVG(t *testing.T) {
	srv := iconServer(t, "icon.svg", []byte(`<!--?xml version="1.0"?--><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><circle cx="5" cy="5" r="4" fill="#f00"/></svg>`))
	img := touchIcon(t, srv)
	if !near(img.At(0, 0), 255, 255, 255, 255) || !near(img.At(90, 30), 255, 255, 255, 255) || !near(img.At(90, 90), 255, 0, 0, 255) {
		t.Fatalf("角 %v 上 %v 中央 %v", img.At(0, 0), img.At(90, 30), img.At(90, 90))
	}

	rec := httptest.NewRecorder()
	srv.manifest(rec, httptest.NewRequest("GET", "/manifest.webmanifest", nil))
	var m struct{ Icons []manifestIcon }
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || len(m.Icons) != 3 {
		t.Fatalf("manifest: %v %s", err, rec.Body)
	}
	for _, icon := range m.Icons {
		name, version, _ := strings.Cut(strings.TrimPrefix(icon.Src, "/api/kagami/branding/icons/"), "?v=")
		r := httptest.NewRequest("GET", icon.Src, nil)
		r.SetPathValue("file", name)
		rec := httptest.NewRecorder()
		srv.brandingIconFile(rec, r)
		c, err := png.DecodeConfig(rec.Body)
		if err != nil || version == "" || icon.Type != "image/png" || icon.Sizes != iconSizeText(c) {
			t.Fatalf("%+v: %v %v", icon, c, err)
		}
	}
	// 通常のアイコンは透けたまま
	files, _ := srv.icons()
	plain, _ := png.Decode(bytes.NewReader(files["icon-192.png"]))
	if !near(plain.At(0, 0), 0, 0, 0, 0) {
		t.Fatalf("地は透けたまま: %v", plain.At(0, 0))
	}
}

func iconSizeText(c image.Config) string {
	b, _ := json.Marshal([]int{c.Width, c.Height})
	return strings.NewReplacer("[", "", "]", "", ",", "x").Replace(string(b))
}

// 地まで塗ってある画像は、余白を足さずにいっぱいに出す。PNG でない画像も変換する
func TestIconFromFilledImage(t *testing.T) {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, filled(300, 300, color.NRGBA{0, 0, 255, 255}), nil); err != nil {
		t.Fatal(err)
	}
	// 拡張子が中身と違っても、中身で見分ける
	img := touchIcon(t, iconServer(t, "icon.png", b.Bytes()))
	if !near(img.At(1, 1), 0, 0, 255, 255) || !near(img.At(178, 178), 0, 0, 255, 255) {
		t.Fatalf("角まで塗る: %v %v", img.At(1, 1), img.At(178, 178))
	}
}

// 縦横の比が違う画像は、つぶさずに中央に置く
func TestIconKeepsAspect(t *testing.T) {
	var b bytes.Buffer
	png.Encode(&b, filled(400, 200, color.NRGBA{0, 128, 0, 255}))
	img := touchIcon(t, iconServer(t, "icon.png", b.Bytes()))
	if !near(img.At(90, 90), 0, 128, 0, 255) || !near(img.At(90, 55), 255, 255, 255, 255) {
		t.Fatalf("中央 %v 上 %v", img.At(90, 90), img.At(90, 55))
	}
}

func TestIconRemadeWhenReplaced(t *testing.T) {
	svg := func(c string) []byte {
		return []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10" fill="` + c + `"/></svg>`)
	}
	srv := iconServer(t, "icon.svg", svg("#f00"))
	_, before := srv.icons()
	os.WriteFile(srv.cfg.AppIcon, svg("#00f"), 0o644)
	os.Chtimes(srv.cfg.AppIcon, time.Time{}, time.Now().Add(time.Minute))
	if img := touchIcon(t, srv); !near(img.At(90, 90), 0, 0, 255, 255) {
		t.Fatalf("替えた画像で作り直す: %v", img.At(90, 90))
	}
	if _, after := srv.icons(); after == before {
		t.Fatal("URL の版も変える")
	}
}

// 読めない画像は、元の画像をそのまま返す（サーバーは動き続ける）
func TestIconUnreadable(t *testing.T) {
	srv := iconServer(t, "icon.png", []byte("\x89PNG\r\n\x1a\nbroken"))
	rec := httptest.NewRecorder()
	srv.appleTouchIcon(rec, httptest.NewRequest("GET", "/apple-touch-icon.png", nil))
	if rec.Code != 200 || !strings.HasSuffix(rec.Body.String(), "broken") {
		t.Fatalf("元の画像: %d", rec.Code)
	}
	if got := srv.notificationIconURL(); got != brandingIconPath {
		t.Fatalf("通知も元の画像: %s", got)
	}
}
