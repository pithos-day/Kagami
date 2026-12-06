package server

import (
	"mime"
	"net/http"
	"path/filepath"
)

// 表示名とアイコンの既定（設定がなければ Kagami のまま）
const defaultAppName = "Kagami"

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
