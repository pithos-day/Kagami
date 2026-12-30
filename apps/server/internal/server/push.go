package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
	"github.com/pithos-day/kagami/apps/server/internal/webpush"
)

// 通知（Web Push）の購読の登録と送信。何をいつ知らせるかは notify.go

const (
	// push サービスに見せる連絡先。サーバーのドメインは外に出さず、配布元を書く
	pushSubject = "https://github.com/pithos-day/Kagami"
	pushTimeout = 15 * time.Second
)

// notification はブラウザの Service Worker（apps/web/public/sw.js）が受け取る形
type notification struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	// URL は押したときに開くページ（/ から始まる）
	URL string `json:"url"`
	// Tag が同じ通知は、新しいもので置き換わる
	Tag  string `json:"tag"`
	Icon string `json:"icon"`
}

func (srv *Server) pushSender() (*webpush.Sender, error) {
	key, err := srv.store.PushKey(webpush.NewKey)
	if err != nil {
		return nil, err
	}
	client := srv.cfg.PushClient
	if client == nil {
		client = &http.Client{Timeout: pushTimeout}
	}
	return webpush.NewSender(key, pushSubject, client)
}

// pushInfo は購読に使う公開鍵と、この人が登録している端末
func (srv *Server) pushInfo(w http.ResponseWriter, r *http.Request) {
	sender, err := srv.pushSender()
	if err != nil {
		srv.cfg.Logger.Error("通知の鍵を用意できません", "err", err)
		writeError(w, http.StatusInternalServerError, "通知の鍵を用意できません")
		return
	}
	endpoints := []string{}
	for _, p := range srv.store.PushSubscriptions(userFrom(r.Context()).ID) {
		endpoints = append(endpoints, p.Endpoint)
	}
	writeJSON(w, http.StatusOK, map[string]any{"publicKey": sender.PublicKey(), "endpoints": endpoints})
}

func (srv *Server) putPushSubscription(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if err := (webpush.Subscription{Endpoint: body.Endpoint, P256dh: body.Keys.P256dh, Auth: body.Keys.Auth}).Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	c, err := r.Cookie(cookieName)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "ログインしてください")
		return
	}
	sub := store.PushSubscription{UserID: userFrom(r.Context()).ID, Endpoint: body.Endpoint, P256dh: body.Keys.P256dh, Auth: body.Keys.Auth}
	if err := srv.store.SetPushSubscription(sub, c.Value); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (srv *Server) deletePushSubscription(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Endpoint string `json:"endpoint"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if err := srv.store.DeletePushSubscription(userFrom(r.Context()).ID, body.Endpoint); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// testPush は、この人の端末の 1 つに試しの通知を送る
func (srv *Server) testPush(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Endpoint string `json:"endpoint"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	for _, p := range srv.store.PushSubscriptions(userFrom(r.Context()).ID) {
		if p.Endpoint != body.Endpoint {
			continue
		}
		sender, err := srv.pushSender()
		if err == nil {
			err = srv.sendPush(r.Context(), sender, p, notification{
				Title: srv.appName(), Body: "この端末に通知が届きます。", URL: "/settings/notifications", Tag: "test",
			})
		}
		switch {
		case errors.Is(err, webpush.ErrGone):
			writeError(w, http.StatusGone, "この端末の通知は無効になっています。もう一度オンにしてください")
		case err != nil:
			srv.cfg.Logger.Warn("試しの通知を送れません", "err", err)
			writeError(w, http.StatusBadGateway, "通知を送れませんでした。サーバーがインターネットにつながっているか確かめてください")
		default:
			w.WriteHeader(http.StatusNoContent)
		}
		return
	}
	writeError(w, http.StatusNotFound, "この端末は登録されていません")
}

// sendPush は端末の 1 つに送る。もう無効な端末は登録から消す
func (srv *Server) sendPush(ctx context.Context, sender *webpush.Sender, p store.PushSubscription, n notification) error {
	n.Icon = srv.notificationIconURL()
	payload, err := json.Marshal(n)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, pushTimeout)
	defer cancel()
	err = sender.Send(ctx, webpush.Subscription{Endpoint: p.Endpoint, P256dh: p.P256dh, Auth: p.Auth}, payload)
	if errors.Is(err, webpush.ErrGone) {
		return errors.Join(err, srv.store.DeletePushSubscription(p.UserID, p.Endpoint))
	}
	return err
}

// notify は kind の通知を、受け取る人の端末すべてに送る。
// 管理者には全部、一般ユーザーには自分が入れた予約（owners）のことだけを知らせる。owners が空なら管理者だけ
func (srv *Server) notify(ctx context.Context, kind string, n notification, owners ...string) {
	for _, u := range srv.store.Users() {
		if u.Role == store.Admin || slices.Contains(owners, u.ID) {
			srv.notifyUser(ctx, u.ID, kind, n)
		}
	}
}

// notifyUser は kind の通知を、userID の端末すべてに送る（その種類を受け取る設定のときだけ）
func (srv *Server) notifyUser(ctx context.Context, userID, kind string, n notification) {
	targets := srv.store.PushSubscriptions(userID)
	if len(targets) == 0 || !wantsNotification(srv.store.Preferences(userID), kind) {
		return
	}
	sender, err := srv.pushSender()
	if err != nil {
		srv.cfg.Logger.Error("通知の鍵を用意できません", "err", err)
		return
	}
	for _, p := range targets {
		if err := srv.sendPush(ctx, sender, p, n); err != nil && !errors.Is(err, webpush.ErrGone) {
			host := ""
			if u, e := url.Parse(p.Endpoint); e == nil {
				host = u.Host
			}
			srv.cfg.Logger.Warn("通知を送れません", "kind", kind, "service", host, "err", err)
		}
	}
}

// wantsNotification は kind の通知を受け取る設定か。設定がなければ受け取る（画面の settingDefaults と同じ）
func wantsNotification(preferences map[string]string, kind string) bool {
	var kinds map[string]bool
	if json.Unmarshal([]byte(preferences["kagami.notifications"]), &kinds) != nil {
		return true
	}
	on, ok := kinds[kind]
	return !ok || on
}
