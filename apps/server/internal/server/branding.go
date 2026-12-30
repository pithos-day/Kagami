package server

import (
	"encoding/json"
	"image"
	_ "image/jpeg" // APP_ICON の大きさを読む
	_ "image/png"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
)

// 表示名とアイコンの既定（設定がなければ Kagami のまま）
const defaultAppName = "Kagami"

// brandingIconPath は差し替えたアイコンの元の画像
const brandingIconPath = "/api/kagami/branding/icon"

// branding は画面に出すアプリ名、アイコンを差し替えているか、「このアプリについて」を出すか。ログイン画面でも使うのでログインは要らない
func (srv *Server) branding(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"name":       srv.appName(),
		"customIcon": srv.cfg.AppIcon != "",
		"about":      !srv.cfg.HideAbout,
	})
}

// appName は画面やエラーに出すアプリ名
func (srv *Server) appName() string {
	if srv.cfg.AppName == "" {
		return defaultAppName
	}
	return srv.cfg.AppName
}

// brandingIcon は設定されたアイコンの画像。設定がなければ 404（画面は同梱のアイコンを使う）
func (srv *Server) brandingIcon(w http.ResponseWriter, r *http.Request) {
	if srv.cfg.AppIcon == "" {
		http.NotFound(w, r)
		return
	}
	if t := mime.TypeByExtension(filepath.Ext(srv.cfg.AppIcon)); t != "" {
		w.Header().Set("Content-Type", t)
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, srv.cfg.AppIcon)
}

type manifestIcon struct {
	Src     string `json:"src"`
	Sizes   string `json:"sizes"`
	Type    string `json:"type,omitempty"`
	Purpose string `json:"purpose,omitempty"`
}

// notificationIconURL は通知に出すアイコン。差し替えたアイコンがあればそれ、なければ同梱のアイコン（apps/web/public）
func (srv *Server) notificationIconURL() string {
	if srv.cfg.AppIcon == "" {
		return "/icon-192.png"
	}
	if files, version := srv.icons(); files != nil {
		return iconFileURL("icon-192.png", version)
	}
	return brandingIconPath
}

// manifest はホーム画面に追加してアプリとして開くための情報。ログイン画面でも読むのでログインは要らない
func (srv *Server) manifest(w http.ResponseWriter, _ *http.Request) {
	icons := []manifestIcon{
		{Src: "/icon-192.png", Sizes: "192x192", Type: "image/png"},
		{Src: "/icon-512.png", Sizes: "512x512", Type: "image/png"},
		// 丸などに切り抜かれても欠けないよう余白を取ってあるので、同じ画像を使う
		{Src: "/icon-512.png", Sizes: "512x512", Type: "image/png", Purpose: "maskable"},
	}
	if files, version := srv.icons(); files != nil {
		icons = []manifestIcon{
			{Src: iconFileURL("icon-192.png", version), Sizes: "192x192", Type: "image/png"},
			{Src: iconFileURL("icon-512.png", version), Sizes: "512x512", Type: "image/png"},
			{Src: iconFileURL("maskable-512.png", version), Sizes: "512x512", Type: "image/png", Purpose: "maskable"},
		}
	} else if srv.cfg.AppIcon != "" {
		icons = []manifestIcon{{
			Src:   brandingIconPath,
			Sizes: iconSizes(srv.cfg.AppIcon),
			Type:  mime.TypeByExtension(filepath.Ext(srv.cfg.AppIcon)),
		}}
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "application/manifest+json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id":               "/",
		"name":             srv.appName(),
		"short_name":       srv.appName(),
		"lang":             "ja",
		"start_url":        "/",
		"scope":            "/",
		"display":          "standalone",
		"background_color": "#ffffff",
		"theme_color":      "#ffffff",
		"icons":            icons,
	})
}

// iconSizes は manifest に書く画像の大きさ。SVG など、大きさを読めないものは any にする
func iconSizes(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return "any"
	}
	defer f.Close()
	c, _, err := image.DecodeConfig(f)
	if err != nil {
		return "any"
	}
	return strconv.Itoa(c.Width) + "x" + strconv.Itoa(c.Height)
}
