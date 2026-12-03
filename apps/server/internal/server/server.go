// Package server は Kagami の入り口。ログインを確かめてから EPGStation と transcoder に転送し、
// 誰が予約したか・誰が視聴しているかを記録する。
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

const (
	cookieName = "kagami_session"
	sessionTTL = 180 * 24 * time.Hour
	// transcoder に視聴者の名前を伝えるヘッダー（transcoder の api.ViewerHeader と同じ）
	viewerHeader = "X-Kagami-Viewer"
)

type Config struct {
	EPGStationURL *url.URL
	TranscoderURL *url.URL
	Logger        *slog.Logger
}

type Server struct {
	cfg        Config
	store      *store.Store
	epg        *httputil.ReverseProxy
	socket     *httputil.ReverseProxy
	transcoder *httputil.ReverseProxy
	client     *http.Client
}

type ctxKey struct{}

func userFrom(ctx context.Context) store.User {
	u, _ := ctx.Value(ctxKey{}).(store.User)
	return u
}

func New(cfg Config, s *store.Store) http.Handler {
	srv := &Server{cfg: cfg, store: s, client: &http.Client{Timeout: 10 * time.Second}}
	srv.epg = &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(cfg.EPGStationURL)
			// 確認済みのパスで送る（/api/epg/* → /api/*）
			r.Out.URL.Path = epgPath(r.In.URL.Path)
			r.Out.URL.RawPath = ""
			// 作成した予約・ルールの ID を読むので、圧縮させない
			if r.In.Method == http.MethodPost {
				r.Out.Header.Del("Accept-Encoding")
			}
		},
		ModifyResponse: srv.recordOwner,
	}
	srv.socket = &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(cfg.EPGStationURL)
	}}
	srv.transcoder = &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(cfg.TranscoderURL)
		// 名前は外から指定させず、ログイン中のユーザーから付ける
		r.Out.Header.Set(viewerHeader, url.QueryEscape(userFrom(r.In.Context()).Name))
	}}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/auth/status", srv.status)
	mux.HandleFunc("POST /api/auth/setup", srv.setup)
	mux.HandleFunc("POST /api/auth/login", srv.login)
	mux.HandleFunc("POST /api/auth/logout", srv.logout)
	mux.Handle("PUT /api/auth/password", srv.requireUser(http.HandlerFunc(srv.changePassword)))

	mux.Handle("GET /api/users", srv.requireAdmin(http.HandlerFunc(srv.listUsers)))
	mux.Handle("POST /api/users", srv.requireAdmin(http.HandlerFunc(srv.createUser)))
	mux.Handle("PUT /api/users/{id}", srv.requireAdmin(http.HandlerFunc(srv.updateUser)))
	mux.Handle("DELETE /api/users/{id}", srv.requireAdmin(http.HandlerFunc(srv.deleteUser)))

	mux.Handle("GET /api/kagami/owners", srv.requireUser(http.HandlerFunc(srv.owners)))
	mux.Handle("GET /api/kagami/tuner", srv.requireUser(http.HandlerFunc(srv.tuner)))

	mux.Handle("/api/epg/", srv.requireUser(http.HandlerFunc(srv.proxyEPG)))
	mux.Handle("/socket.io/", srv.requireUser(srv.socket))
	// セッションの一覧には他人のセッション ID が含まれうるので、外には出さない（/api/kagami/tuner を使う）
	mux.Handle("GET /api/play/sessions", http.NotFoundHandler())
	mux.Handle("/api/play/", srv.requireUser(srv.transcoder))

	return logRequests(sameOrigin(mux), cfg.Logger)
}

func epgPath(p string) string {
	return "/api" + strings.TrimPrefix(path.Clean(p), "/api/epg")
}

func (srv *Server) proxyEPG(w http.ResponseWriter, r *http.Request) {
	allowed, found := epgAccess(r.Method, epgPath(r.URL.Path), userFrom(r.Context()))
	switch {
	case !found:
		writeError(w, http.StatusNotFound, "この操作は Kagami からは使えません")
	case !allowed:
		writeError(w, http.StatusForbidden, "この操作は管理者だけができます")
	default:
		srv.epg.ServeHTTP(w, r)
	}
}

// recordOwner は予約とルールを作ったユーザーを記録する
func (srv *Server) recordOwner(res *http.Response) error {
	req := res.Request
	if req.Method != http.MethodPost || res.StatusCode/100 != 2 {
		return nil
	}
	p := req.URL.Path
	if p != "/api/reserves" && p != "/api/rules" {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	res.Body.Close()
	res.Body = io.NopCloser(bytes.NewReader(body))
	if err != nil {
		return err
	}
	var created struct {
		ReserveID int64 `json:"reserveId"`
		RuleID    int64 `json:"ruleId"`
	}
	user := userFrom(req.Context())
	if json.Unmarshal(body, &created) != nil {
		return nil
	}
	switch {
	case p == "/api/reserves" && created.ReserveID > 0:
		err = srv.store.SetReserveOwner(created.ReserveID, user.ID)
	case p == "/api/rules" && created.RuleID > 0:
		err = srv.store.SetRuleOwner(created.RuleID, user.ID)
	}
	if err != nil {
		srv.cfg.Logger.Warn("作成者を記録できません", "err", err)
	}
	return nil
}

func (srv *Server) currentUser(r *http.Request) (store.User, bool) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return store.User{}, false
	}
	return srv.store.SessionUser(c.Value)
}

func (srv *Server) requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := srv.currentUser(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "ログインしてください")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)))
	})
}

func (srv *Server) requireAdmin(next http.Handler) http.Handler {
	return srv.requireUser(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if userFrom(r.Context()).Role != store.Admin {
			writeError(w, http.StatusForbidden, "この操作は管理者だけができます")
			return
		}
		next.ServeHTTP(w, r)
	}))
}

// sameOrigin は別のサイトから送られた書き込みを断る（Cookie の SameSite=Lax と二重の守り）
func sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if origin := r.Header.Get("Origin"); origin != "" {
				u, err := url.Parse(origin)
				if err != nil || u.Host != r.Host {
					writeError(w, http.StatusForbidden, "別のサイトからの操作は受け付けません")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

type userView struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Role      store.Role `json:"role"`
	CreatedAt time.Time  `json:"createdAt"`
}

func viewOf(u store.User) userView {
	return userView{ID: u.ID, Name: u.Name, Role: u.Role, CreatedAt: u.CreatedAt}
}

func (srv *Server) status(w http.ResponseWriter, r *http.Request) {
	res := map[string]any{"setupRequired": srv.store.SetupRequired()}
	if u, ok := srv.currentUser(r); ok {
		res["user"] = viewOf(u)
	}
	writeJSON(w, http.StatusOK, res)
}

type credentials struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

func (srv *Server) setup(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if !readJSON(w, r, &c) {
		return
	}
	u, err := srv.store.Setup(c.Name, c.Password)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	srv.cfg.Logger.Info("最初の管理者を作りました", "name", u.Name)
	srv.startSession(w, u)
}

func (srv *Server) login(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if !readJSON(w, r, &c) {
		return
	}
	u, err := srv.store.Authenticate(c.Name, c.Password)
	if err != nil {
		// 総当たりを遅くする
		time.Sleep(time.Second)
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	srv.startSession(w, u)
}

func (srv *Server) startSession(w http.ResponseWriter, u store.User) {
	token, err := srv.store.CreateSession(u.ID, sessionTTL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "ログインを保存できません")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(sessionTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]any{"user": viewOf(u)})
}

func (srv *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		_ = srv.store.DeleteSession(c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	w.WriteHeader(http.StatusNoContent)
}

func (srv *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Current string `json:"currentPassword"`
		New     string `json:"newPassword"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	u := userFrom(r.Context())
	if _, err := srv.store.Authenticate(u.Name, body.Current); err != nil {
		writeError(w, http.StatusBadRequest, "今のパスワードが違います")
		return
	}
	if err := srv.store.SetPassword(u.ID, body.New); err != nil {
		writeStoreError(w, err)
		return
	}
	// ほかの端末のログインは切れるので、この端末だけ入り直す
	srv.startSession(w, u)
}

func (srv *Server) listUsers(w http.ResponseWriter, _ *http.Request) {
	users := srv.store.Users()
	views := make([]userView, len(users))
	for i, u := range users {
		views[i] = viewOf(u)
	}
	writeJSON(w, http.StatusOK, views)
}

func (srv *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var body struct {
		credentials
		Role store.Role `json:"role"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Role == "" {
		body.Role = store.Member
	}
	u, err := srv.store.CreateUser(body.Name, body.Password, body.Role)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, viewOf(u))
}

func (srv *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Role     store.Role `json:"role"`
		Password string     `json:"password"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	if body.Role != "" {
		if err := srv.store.SetRole(id, body.Role); err != nil {
			writeStoreError(w, err)
			return
		}
	}
	if body.Password != "" {
		if err := srv.store.SetPassword(id, body.Password); err != nil {
			writeStoreError(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (srv *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	if err := srv.store.DeleteUser(r.PathValue("id")); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (srv *Server) owners(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, srv.store.Owners())
}

// tuner はチューナーを今誰が使っているか（視聴と録画）を返す
func (srv *Server) tuner(w http.ResponseWriter, r *http.Request) {
	type viewer struct {
		Name      string `json:"name"`
		ChannelID int64  `json:"channelId"`
	}
	type recording struct {
		Name      string `json:"name"`
		ChannelID int64  `json:"channelId"`
		EndAt     int64  `json:"endAt"`
	}
	res := struct {
		Viewers    []viewer    `json:"viewers"`
		Recordings []recording `json:"recordings"`
	}{Viewers: []viewer{}, Recordings: []recording{}}

	var sessions []struct {
		Viewer string `json:"viewer"`
		Source struct {
			Kind      string `json:"kind"`
			ChannelID int64  `json:"channelId"`
		} `json:"source"`
	}
	if err := srv.getJSON(r.Context(), srv.cfg.TranscoderURL.JoinPath("/api/play/sessions"), &sessions); err != nil {
		writeError(w, http.StatusBadGateway, "transcoder に接続できません")
		return
	}
	for _, s := range sessions {
		// チューナーを使うのはライブだけ
		if s.Source.Kind == "live" {
			name, _ := url.QueryUnescape(s.Viewer)
			res.Viewers = append(res.Viewers, viewer{Name: name, ChannelID: s.Source.ChannelID})
		}
	}

	var recs struct {
		Records []recording `json:"records"`
	}
	u := srv.cfg.EPGStationURL.JoinPath("/api/recording")
	u.RawQuery = "isHalfWidth=true"
	if err := srv.getJSON(r.Context(), u, &recs); err != nil {
		writeError(w, http.StatusBadGateway, "EPGStation に接続できません")
		return
	}
	res.Recordings = append(res.Recordings, recs.Records...)
	writeJSON(w, http.StatusOK, res)
}

func (srv *Server) getJSON(ctx context.Context, u *url.URL, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	res, err := srv.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New(res.Status)
	}
	return json.NewDecoder(res.Body).Decode(v)
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "リクエストの形が正しくありません")
		return false
	}
	return true
}

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrNameTaken), errors.Is(err, store.ErrLastAdmin), errors.Is(err, store.ErrAlreadySetup):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// Unwrap は socket.io の WebSocket（Hijack）や Flush を通すため
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func logRequests(next http.Handler, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if rec.status >= 400 && rec.status != http.StatusUnauthorized {
			logger.Info("リクエストが失敗しました", "method", r.Method, "path", r.URL.Path, "status", rec.status)
		}
	})
}
