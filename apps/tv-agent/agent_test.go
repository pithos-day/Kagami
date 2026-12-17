package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestOSDName(t *testing.T) {
	cases := map[string]string{
		"":                     "Kagami",
		"Kagami":               "Kagami",
		"  WebTV  ":            "WebTV",
		"リビングのテレビ":             "Kagami",
		"A very long app name": "A very long ap",
		"tab\tname":            "Kagami",
	}
	for in, want := range cases {
		if got := osdName(in); got != want {
			t.Errorf("osdName(%q) = %q、%q のはず", in, got, want)
		}
	}
}

func TestParsePhysAddr(t *testing.T) {
	out := "Driver Info:\n\tDriver Name                : vc4_hdmi\n\tPhysical Address           : 1.0.0.0\n"
	if got := parsePhysAddr(out); got != "1.0.0.0" {
		t.Fatalf("物理アドレス: %q", got)
	}
	if got := parsePhysAddr("\tPhysical Address           : f.f.f.f\n"); got != "" {
		t.Fatalf("つながっていない口は空: %q", got)
	}
}

func TestConfig(t *testing.T) {
	st := state{dir: t.TempDir()}
	if _, err := normalizeServer("192.168.11.33:20003"); err == nil {
		t.Fatal("http:// のない URL は断る")
	}
	if _, err := normalizeServer("http://kagami/sub"); err == nil {
		t.Fatal("パスの付いた URL は断る")
	}
	if err := os.WriteFile(st.path("config.json"), []byte(`{"server":"http://old:1","debugPort":9300}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.setServer("http://192.168.11.33:20003/"); err != nil {
		t.Fatal(err)
	}
	cfg, err := st.loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server != "http://192.168.11.33:20003" || cfg.debugPort() != 9300 {
		t.Fatalf("server だけを書き換え、ほかは残す: %+v", cfg)
	}
	if !cfg.cecEnabled() || cfg.browser()[0] != "cage" {
		t.Fatalf("既定は CEC を使い、cage で起動する: %+v", cfg)
	}

	if st.token() != "" {
		t.Fatal("最初はトークンがない")
	}
	if err := st.setToken("abc"); err != nil {
		t.Fatal(err)
	}
	if st.token() != "abc" {
		t.Fatalf("トークン: %q", st.token())
	}
	if fi, _ := os.Stat(st.path("token")); fi.Mode().Perm() != 0o600 {
		t.Fatalf("トークンは本人だけが読める: %v", fi.Mode())
	}
	if err := st.setToken(""); err != nil || st.token() != "" {
		t.Fatalf("トークンを消す: %v", err)
	}
}

// 配っているものが違えば、取ってきて確かめてから入れ替える
func TestUpdater(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "kagami-tv")
	old := []byte("#!/bin/sh\necho old\n")
	if err := os.WriteFile(exe, old, 0o755); err != nil {
		t.Fatal(err)
	}
	sum := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	next := []byte("#!/bin/sh\necho new\n")
	served := next
	key := runtime.GOOS + "-" + runtime.GOARCH
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tv/agent/manifest":
			_ = json.NewEncoder(w).Encode(map[string]any{"files": map[string]any{
				key: map[string]string{"sha256": sum(next), "path": "/api/tv/agent/bin"},
			}})
		case "/api/tv/agent/bin":
			_, _ = w.Write(served)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	u := &updater{k: newKagami(srv.URL), exe: exe, sha: sum(old), log: func(string, ...any) {}}

	// 途中で壊れたもの（SHA-256 が違う）は入れない
	served = []byte("broken")
	if err := u.check(context.Background()); err == nil || errors.Is(err, errUpdated) {
		t.Fatalf("SHA-256 が違えば入れ替えない: %v", err)
	}
	if b, _ := os.ReadFile(exe); string(b) != string(old) {
		t.Fatal("入れ替えに失敗したら今のまま")
	}

	served = next
	if err := u.check(context.Background()); !errors.Is(err, errUpdated) {
		t.Fatalf("新しいものに入れ替える: %v", err)
	}
	if b, _ := os.ReadFile(exe); string(b) != string(next) {
		t.Fatal("新しいものになっている")
	}
	if b, _ := os.ReadFile(exe + ".prev"); string(b) != string(old) {
		t.Fatal("前のものを .prev に残す")
	}

	u.sha = sum(next)
	if err := u.check(context.Background()); err != nil {
		t.Fatalf("同じなら何もしない: %v", err)
	}
}

func TestDisableTranslate(t *testing.T) {
	dir := t.TempDir()
	if err := disableTranslate(dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "Default", "Preferences")
	if b, _ := os.ReadFile(path); string(b) != `{"translate":{"enabled":false}}` {
		t.Fatalf("新しく書く: %s", b)
	}
	// Chromium が書いたほかの設定は残す
	if err := os.WriteFile(path, []byte(`{"profile":{"name":"x"},"translate":{"enabled":true,"x":1}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := disableTranslate(dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != `{"profile":{"name":"x"},"translate":{"enabled":false,"x":1}}` {
		t.Fatalf("ほかの設定を残す: %s", b)
	}
}

func TestHDMICard(t *testing.T) {
	root := t.TempDir()
	put := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, path), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := hdmiCard(root); got != "" {
		t.Fatalf("HDMI がなければ空: %q", got)
	}
	put("sys/class/drm/card1-HDMI-A-1/status", "disconnected\n")
	put("sys/class/drm/card1-HDMI-A-2/status", "connected\n")
	if got := hdmiCard(root); got != "" {
		t.Fatalf("ALSA のカードがなければ空: %q", got)
	}
	put("proc/asound/vc4hdmi0/id", "vc4hdmi0\n")
	put("proc/asound/vc4hdmi1/id", "vc4hdmi1\n")
	if got := hdmiCard(root); got != "vc4hdmi1" || alsaDevice(got) != "hdmi:CARD=vc4hdmi1,DEV=0" {
		t.Fatalf("つながっている 2 番の口: %q", got)
	}
}

func TestFindPulseSink(t *testing.T) {
	out := []byte(`[
		{"name":"alsa_output.platform-fe00b840.mailbox.stereo-fallback","properties":{"alsa.card_name":"bcm2835 Headphones"}},
		{"name":"alsa_output.platform-fef05700.hdmi.hdmi-stereo","properties":{"alsa.card_name":"vc4-hdmi-1"}}
	]`)
	if got := findPulseSink(out, "vc4hdmi1"); got != "alsa_output.platform-fef05700.hdmi.hdmi-stereo" {
		t.Fatalf("つながっている口のシンク: %q", got)
	}
	if got := findPulseSink(out, "vc4hdmi0"); got != "" {
		t.Fatalf("シンクがなければ空: %q", got)
	}
	if got := findPulseSink([]byte("Connection failure"), "vc4hdmi1"); got != "" {
		t.Fatalf("読めなければ空: %q", got)
	}
}

func TestHiddenCursor(t *testing.T) {
	dir := t.TempDir()
	env, err := hiddenCursorEnv(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(env) != 3 || env[0] != "XCURSOR_PATH="+dir {
		t.Fatalf("テーマの場所を渡す: %v", env)
	}
	b, err := os.ReadFile(filepath.Join(dir, hiddenCursorTheme, "cursors", "default"))
	if err != nil {
		t.Fatal(err)
	}
	// ヘッダー 16 + 目次 12 + 画像のヘッダー 36 + 1 画素 4
	if len(b) != 68 || string(b[:4]) != "Xcur" {
		t.Fatalf("Xcursor のファイル: %d %q", len(b), b[:4])
	}
}

// Chromium が自分で終了したら、session は後片付けで止まらずに戻る（戻らないと Chromium を起動し直せない）
func TestSessionReturnsWhenBrowserExits(t *testing.T) {
	if _, err := os.Stat("/bin/true"); err != nil {
		t.Skip("/bin/true がありません")
	}
	a := &agent{
		st: state{dir: t.TempDir()},
		// だれも待ち受けていないポートにして、DevTools にはつながらないようにする
		cfg:          config{Browser: []string{"/bin/true"}, DebugPort: 1},
		log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		tokenChanged: make(chan struct{}, 1),
	}
	done := make(chan error, 1)
	go func() { done <- a.session(context.Background()) }()
	select {
	case err := <-done:
		if !errors.Is(err, errBrowserExited) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("Chromium が終了しても session が戻りません")
	}
}
