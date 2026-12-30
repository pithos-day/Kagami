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
	"slices"
	"strings"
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

const (
	cecOff     = "\tPhysical Address           : f.f.f.f\n\tLogical Address Mask       : 0x0000\n"
	cecNoClaim = "\tPhysical Address           : 3.0.0.0\n\tLogical Address Mask       : 0x0000\n"
	cecOn      = "\tPhysical Address           : 3.0.0.0\n\tLogical Address Mask       : 0x0010\n"
)

// fakeCEC は cec-ctl の代わり。cec1 の状態は確かめるたびに states を順に返し（最後のものを続ける）、cec0 はいつも切れている
func fakeCEC(states []string, rawDenied bool) (*cec, *[]string) {
	sent := &[]string{}
	c := &cec{
		devices: []string{"/dev/cec0", "/dev/cec1"},
		log:     func(string, ...any) {},
		sleep:   func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
		// 切断のあとの待ちはテストごとに短くする
		lostDelay: time.Hour,
	}
	c.exec = func(_ context.Context, bin string, args ...string) (string, error) {
		dev, rest := args[1], args[2:]
		if len(rest) > 0 {
			*sent = append(*sent, strings.Join(append([]string{filepath.Base(filepath.Dir(bin)), dev}, rest...), " "))
			if bin == rawCECCtl && rawDenied {
				// 本物も、断られても終了コードは 0
				return "Transmit from Playback Device 1 to TV (4 to 0):\n", nil
			}
			return "\tSequence: 1 Tx Timestamp: 1.000000s\n", nil
		}
		if dev == "/dev/cec0" {
			return cecOff, nil
		}
		out := states[0]
		if len(states) > 1 {
			states = states[1:]
		}
		return out, nil
	}
	return c, sent
}

func TestCECPowerOn(t *testing.T) {
	const (
		raw0   = "kagami-tv /dev/cec0 --raw-msg --from 4 --to 0 --image-view-on"
		raw1   = "kagami-tv /dev/cec1 --raw-msg --from 4 --to 0 --image-view-on"
		plain0 = ". /dev/cec0 --to 0 --image-view-on"
		plain1 = ". /dev/cec1 --to 0 --image-view-on"
		active = ". /dev/cec1 --to 15 --active-source phys-addr=3.0.0.0"
	)
	cases := []struct {
		name   string
		states []string
		denied bool
		want   []string
	}{
		{"つながっていれば、つながっている口にだけ普通に送る", []string{cecOn}, false, []string{plain1, active}},
		{"切れていれば再生機器として送り、論理アドレスが取れてから入力を 2 回切り替える",
			[]string{cecOff, cecOff, cecNoClaim, cecOn}, false, []string{raw0, raw1, active, active}},
		{"権限がなければ未登録の機器として送る",
			[]string{cecOff, cecOn}, true, []string{raw0, plain0, raw1, plain1, active, active}},
		{"消した直後で、つながっていても続けて切れたら、つけ直す",
			[]string{cecOn, cecOn, cecOff, cecOn}, false, []string{plain1, active, raw0, raw1, active, active}},
		{"つながらなければ入力は切り替えない", []string{cecOff}, false, []string{raw0, raw1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, sent := fakeCEC(tc.states, tc.denied)
			c.powerOn(t.Context())
			if !slices.Equal(*sent, tc.want) {
				t.Fatalf("送ったもの:\n%s\n期待:\n%s", strings.Join(*sent, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

func TestCECPowerOffCancelsWake(t *testing.T) {
	c, _ := fakeCEC([]string{cecOff}, false)
	waiting, stopped := make(chan struct{}), make(chan struct{})
	c.sleep = func(ctx context.Context, _ time.Duration) error {
		close(waiting)
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	}
	c.setPower(t.Context(), true)
	<-waiting
	c.setPower(t.Context(), false)
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("TV を消したら、つながるのを待つのをやめる")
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
