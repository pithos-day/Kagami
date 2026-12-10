package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// 状態のディレクトリ（/var/lib/kagami-tv）の中身:
//
//	config.json  server の URL など（install.sh が書く）
//	token        TV のトークン（視聴用ページで登録したときに Chromium から読む）
//	bin/         kagami-tv 本体（server から取り直して入れ替える）
//	chromium/    Chromium のプロファイル（いつ消してもよい。Cookie は起動のたびに入れ直す）
const defaultStateDir = "/var/lib/kagami-tv"

type config struct {
	// Server は Kagami の URL（http://192.168.11.33:20003 など）
	Server string `json:"server"`
	// Browser は Chromium を起動するコマンド。既定は cage の上で chromium を全画面で出す
	Browser []string `json:"browser,omitempty"`
	// BrowserArgs は Chromium に足す引数
	BrowserArgs []string `json:"browserArgs,omitempty"`
	// DebugPort は Chromium の DevTools のポート（127.0.0.1 だけで開く）
	DebugPort int `json:"debugPort,omitempty"`
	// AudioDevice は音を出す ALSA のデバイス（hdmi:CARD=vc4hdmi1,DEV=0 など）。
	// 空なら、つながっている HDMI の口を調べて決める（決められなければ Chromium に任せる）
	AudioDevice string `json:"audioDevice,omitempty"`
	// CEC を使うか（既定は使う。/dev/cec* と cec-ctl がなければ使わない）
	CEC *bool `json:"cec,omitempty"`
}

var defaultBrowser = []string{"cage", "--", "chromium"}

func (c config) browser() []string {
	if len(c.Browser) > 0 {
		return c.Browser
	}
	return defaultBrowser
}

func (c config) debugPort() int {
	if c.DebugPort > 0 {
		return c.DebugPort
	}
	return 9223
}

func (c config) cecEnabled() bool { return c.CEC == nil || *c.CEC }

func normalizeServer(s string) (string, error) {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" {
		return "", fmt.Errorf("server の URL が正しくありません（http://host:port の形）: %q", s)
	}
	return s, nil
}

type state struct{ dir string }

func (s state) path(name string) string { return filepath.Join(s.dir, name) }

func (s state) loadConfig() (config, error) {
	var c config
	b, err := os.ReadFile(s.path("config.json"))
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("config.json を読めません: %w", err)
	}
	c.Server, err = normalizeServer(c.Server)
	return c, err
}

// setServer は config.json の server だけを書き換え、ほかの項目は残す
func (s state) setServer(server string) error {
	server, err := normalizeServer(server)
	if err != nil {
		return err
	}
	raw := map[string]any{}
	if b, err := os.ReadFile(s.path("config.json")); err == nil {
		if err := json.Unmarshal(b, &raw); err != nil {
			return fmt.Errorf("config.json を読めません: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	raw["server"] = server
	b, _ := json.MarshalIndent(raw, "", "  ")
	return writeFileAtomic(s.path("config.json"), append(b, '\n'), 0o600)
}

func (s state) token() string {
	b, err := os.ReadFile(s.path("token"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func (s state) setToken(token string) error {
	if token == "" {
		err := os.Remove(s.path("token"))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return writeFileAtomic(s.path("token"), []byte(token+"\n"), 0o600)
}

func writeFileAtomic(name string, b []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	tmp := name + ".tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	return os.Rename(tmp, name)
}
