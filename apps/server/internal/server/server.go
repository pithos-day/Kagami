// Package server は Kagami の入り口。ログインを確かめてから EPGStation と transcoder に転送し、
// 誰が予約したか・誰が視聴しているかを記録する。
package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // アイコンの形式を確かめる
	_ "image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/atomicfile"
	"github.com/pithos-day/kagami/apps/server/internal/store"
)

const (
	cookieName = "kagami_session"
	sessionTTL = 180 * 24 * time.Hour
	// transcoder に視聴者のユーザー ID を伝えるヘッダー（transcoder の api.ViewerHeader と同じ）
	viewerHeader = "X-Kagami-Viewer"
	// アイコンの画像は画面側で 256px 四方に縮めてから送る
	maxAvatarBytes = 2 << 20
	maxAvatarSide  = 1024
)

type Config struct {
	EPGStationURL *url.URL
	TranscoderURL *url.URL
	// JikkyoURL は実況コメントの NX-Jikkyo（番組情報を取り次ぐ）
	JikkyoURL *url.URL
	// NicoAPIURL はニコニコの API（実況コメントのリストに出すユーザー名とアイコンを引く）
	NicoAPIURL *url.URL
	// AvatarDir はアップロードされたアイコンの置き場所
	AvatarDir string
	// HistoryDir は視聴履歴のサムネイルの置き場所
	HistoryDir string
	// CommentsDir は録画の実況コメントの置き場所（空なら保存しない）
	CommentsDir string
	// ClipsDir はクリップの mp4・縮小画像・実況コメントの置き場所（空ならクリップを作れない）
	ClipsDir string
	// ThumbnailsDir は録画のサムネイルに選んだ場面と画像の置き場所（空なら再起動したら選び直す）
	ThumbnailsDir string
	// AppName・AppIcon は画面に出すアプリ名とアイコンの画像（空なら Kagami のまま）
	AppName string
	AppIcon string
	// IconConverter は AppIcon を PNG にするコマンド（空なら rsvg-convert）
	IconConverter string
	// HideAbout は「このアプリについて」のページを出さない
	HideAbout bool
	// Archive は録画を保存用の mp4 に自動でエンコードする。ArchiveDir は字幕と副音声の置き場所、
	// ArchiveTSRetention はエンコードが終わってから元の TS を消すまでの時間
	Archive bool
	// ArchiveExisting は、Kagami を入れる前からある録画もエンコードするか
	ArchiveExisting    bool
	ArchiveDir         string
	ArchiveTSRetention time.Duration
	// Programs は終わった番組を残しておく（nil なら番組表に足さない）
	Programs *ProgramArchive
	// LiveThumbnails は集めた放送中の番組のサムネイル（nil なら集めず、何も配らない）
	LiveThumbnails *LiveThumbnails
	// CanceledReserves は Kagami から取り消した予約（nil なら覚えない）
	CanceledReserves *CanceledReserves
	// PushClient は通知を push サービスに送るクライアント（nil なら既定。テストで差し替える）
	PushClient *http.Client
	Logger     *slog.Logger
	// TVAgentDir は配る kagami-tv のバイナリ（kagami-tv-linux-arm64 など）の置き場所（空なら /usr/local/share/kagami-tv）
	TVAgentDir string
	// TVOfflineGrace は視聴用ページとの接続が切れてから TV をオフにするまでの時間（0 なら 90 秒）
	TVOfflineGrace time.Duration
}

type Server struct {
	cfg               Config
	store             *store.Store
	epg               *httputil.ReverseProxy
	socket            *httputil.ReverseProxy
	transcoder        *httputil.ReverseProxy
	client            *http.Client
	usage             usageCache
	iconFiles         iconCache
	jikkyo            jikkyoCache
	threads           threadCache
	nicoCache         nicoUserCache
	related           relatedCache
	commentCountCache commentCountCache
	thumbPicks        thumbPickCache
	// rawSaveMu は、視聴したときの TS から同じ番組を同時に保存しないようにする
	rawSaveMu sync.Mutex
	// ruleSwapMu は、ルールの並べ替えを同時にしないようにする
	ruleSwapMu sync.Mutex
	ruleSkips  ruleSkips
	logins     loginLimiter
	// tvs はテレビにつないだ視聴用ページの接続と、登録を待っているコード
	tvs tvHub
	// agents は配る kagami-tv のバイナリ
	agents tvAgents
	// background は応答を返したあとも続ける処理（テストで終わるのを待つ）
	background sync.WaitGroup
}

type ctxKey struct{}

func userFrom(ctx context.Context) store.User {
	u, _ := ctx.Value(ctxKey{}).(store.User)
	return u
}

func New(cfg Config, s *store.Store) http.Handler {
	h, _ := newHandler(cfg, s)
	return h
}

// newHandler は New と同じものと、その Server（テストで裏の処理を待つのに使う）
func newHandler(cfg Config, s *store.Store) (http.Handler, *Server) {
	srv := &Server{cfg: cfg, store: s, client: &http.Client{Timeout: 10 * time.Second}}
	srv.startTVs()
	srv.agents.dir = cfg.TVAgentDir
	if srv.agents.dir == "" {
		srv.agents.dir = defaultTVAgentDir
	}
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
			// 番組表は終わった番組を足すので、圧縮させない
			if srv.fillsSchedules(r.In.Method, r.Out.URL.Path) {
				r.Out.Header.Del("Accept-Encoding")
			}
		},
		ModifyResponse: srv.modifyEPGResponse,
	}
	srv.socket = &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(cfg.EPGStationURL)
	}}
	srv.transcoder = &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(cfg.TranscoderURL)
		// 視聴者は外から指定させず、ログイン中のユーザーから付ける
		r.Out.Header.Set(viewerHeader, userFrom(r.In.Context()).ID)
	}}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/auth/status", srv.status)
	mux.HandleFunc("GET /api/kagami/branding", srv.branding)
	mux.HandleFunc("GET /api/kagami/branding/icon", srv.brandingIcon)
	mux.HandleFunc("GET /api/kagami/branding/icons/{file}", srv.brandingIconFile)
	mux.HandleFunc("GET /manifest.webmanifest", srv.manifest)
	// ファビコンとホーム画面のアイコン。HTML が最初に読む URL で差し替えたアイコンを返す。
	// 設定がなければ 404 を返し、proxy が web の同梱のアイコンに回す
	mux.HandleFunc("GET /favicon.svg", srv.brandingIcon)
	mux.HandleFunc("GET /apple-touch-icon.png", srv.appleTouchIcon)
	mux.HandleFunc("POST /api/auth/setup", srv.setup)
	mux.HandleFunc("POST /api/auth/login", srv.login)
	mux.HandleFunc("POST /api/auth/logout", srv.logout)
	mux.Handle("PUT /api/auth/password", srv.requireUser(http.HandlerFunc(srv.changePassword)))
	mux.Handle("PUT /api/auth/profile", srv.requireUser(http.HandlerFunc(srv.updateProfile)))
	mux.Handle("PUT /api/auth/avatar", srv.requireUser(http.HandlerFunc(srv.putAvatar)))
	mux.Handle("DELETE /api/auth/avatar", srv.requireUser(http.HandlerFunc(srv.deleteAvatar)))

	mux.Handle("GET /api/users", srv.requireAdmin(http.HandlerFunc(srv.listUsers)))
	mux.Handle("POST /api/users", srv.requireAdmin(http.HandlerFunc(srv.createUser)))
	mux.Handle("PUT /api/users/{id}", srv.requireAdmin(http.HandlerFunc(srv.updateUser)))
	mux.Handle("DELETE /api/users/{id}", srv.requireAdmin(http.HandlerFunc(srv.deleteUser)))

	// 端末の時計のずれを求める（手元の画面で TV と同じ場面を流す）。TV からも使う
	mux.Handle("GET /api/kagami/clock", srv.requireViewer(nil, http.HandlerFunc(srv.clock)))
	mux.Handle("GET /api/kagami/people", srv.requireUser(http.HandlerFunc(srv.people)))
	mux.Handle("GET /api/kagami/avatars/{id}", srv.requireUser(http.HandlerFunc(srv.avatar)))
	mux.Handle("GET /api/kagami/owners", srv.requireUser(http.HandlerFunc(srv.owners)))
	mux.Handle("GET /api/kagami/tuner", srv.requireUser(http.HandlerFunc(srv.tuner)))
	mux.Handle("GET /api/kagami/home", srv.requireUser(http.HandlerFunc(srv.home)))
	mux.Handle("GET /api/kagami/storage", srv.requireUser(http.HandlerFunc(srv.storage)))
	mux.Handle("PUT /api/kagami/storage", srv.requireAdmin(http.HandlerFunc(srv.updateStorageLimit)))
	mux.Handle("GET /api/kagami/encoding", srv.requireAdmin(http.HandlerFunc(srv.encoding)))
	mux.Handle("PUT /api/kagami/encoding", srv.requireAdmin(http.HandlerFunc(srv.updateEncoding)))
	mux.Handle("GET /api/kagami/jikkyo/channels", srv.requireViewer(nil, http.HandlerFunc(srv.jikkyoChannels)))
	mux.Handle("GET /api/kagami/jikkyo/users", srv.requireUser(http.HandlerFunc(srv.jikkyoUsers)))
	mux.Handle("GET /api/kagami/jikkyo/{id}/comments", srv.requireViewer(nil, http.HandlerFunc(srv.jikkyoComments)))
	mux.Handle("GET /api/kagami/recorded/{id}/related", srv.requireUser(http.HandlerFunc(srv.relatedRecordings)))
	mux.Handle("GET /api/kagami/recorded/{id}/comments", srv.requireViewer(srv.tvRecordedAllowed, http.HandlerFunc(srv.recordedComments)))
	mux.Handle("GET /api/kagami/recorded/{id}/thumbnail-scene", srv.requireUser(http.HandlerFunc(srv.thumbnailScene)))
	mux.Handle("GET /api/kagami/recorded/{id}/thumbnail.jpg", srv.requireUser(http.HandlerFunc(srv.thumbnailImage)))
	// TV も流している録画・チャンネルの CM の区間を読む（TV の外観設定の CM の自動スキップと、CM の間の音量・明るさ）
	mux.Handle("GET /api/kagami/recorded/{id}/cm", srv.requireViewer(srv.tvRecordedAllowed, http.HandlerFunc(srv.recordedCM)))
	mux.Handle("GET /api/kagami/live/{channelId}/cm", srv.requireViewer(srv.tvLiveAllowed, http.HandlerFunc(srv.liveCM)))
	mux.Handle("GET /api/kagami/live/{channelId}/cm/events", srv.requireViewer(srv.tvLiveAllowed, http.HandlerFunc(srv.liveCMEvents)))
	mux.Handle("GET /api/kagami/cm-library", srv.requireAdmin(http.HandlerFunc(srv.cmLibraryEntries)))
	mux.Handle("PUT /api/kagami/cm-library/{id}/verdict", srv.requireAdmin(http.HandlerFunc(srv.putCMLibraryVerdict)))
	mux.Handle("GET /api/kagami/cm-library/{id}/video", srv.requireAdmin(srv.serveCMLibraryFile("clip.mp4")))
	mux.Handle("GET /api/kagami/cm-library/{id}/thumbnail", srv.requireAdmin(srv.serveCMLibraryFile("thumb.jpg")))
	mux.Handle("GET /api/kagami/cm-settings", srv.requireAdmin(http.HandlerFunc(srv.cmSettings)))
	mux.Handle("PUT /api/kagami/cm-settings", srv.requireAdmin(http.HandlerFunc(srv.updateCMSettings)))
	mux.Handle("GET /api/kagami/recorded-meta", srv.requireUser(http.HandlerFunc(srv.recordedMeta)))
	mux.Handle("PUT /api/kagami/recorded/{id}/favorite", srv.requireUser(http.HandlerFunc(srv.setFavorite(true))))
	mux.Handle("DELETE /api/kagami/recorded/{id}/favorite", srv.requireUser(http.HandlerFunc(srv.setFavorite(false))))
	// TV が録画を流しているあいだは、その録画の視聴位置・字幕・副音声・実況コメントを TV からも使える（tv.go）
	mux.Handle("PUT /api/kagami/recorded/{id}/progress", srv.requireViewer(srv.tvRecordedAllowed, http.HandlerFunc(srv.putProgress)))
	mux.Handle("GET /api/kagami/recorded/{id}/captions", srv.requireViewer(srv.tvRecordedAllowed, srv.serveArchiveFile(captionsFile)))
	mux.Handle("GET /api/kagami/recorded/{id}/sub-audio", srv.requireViewer(srv.tvRecordedAllowed, srv.serveArchiveFile(subAudioFile)))
	mux.Handle("POST /api/kagami/recorded/{id}/archive/retry", srv.requireAdmin(http.HandlerFunc(srv.retryArchive)))

	mux.Handle("GET /api/kagami/rawts", srv.requireUser(http.HandlerFunc(srv.rawCoverage)))
	mux.Handle("POST /api/kagami/rawts/save", srv.requireUser(http.HandlerFunc(srv.saveFromRawTS)))
	mux.Handle("GET /api/kagami/history", srv.requireUser(http.HandlerFunc(srv.history)))
	mux.Handle("POST /api/kagami/history", srv.requireViewer(nil, http.HandlerFunc(srv.recordHistory)))
	mux.Handle("DELETE /api/kagami/history/{id}", srv.requireUser(http.HandlerFunc(srv.deleteHistory)))
	mux.Handle("GET /api/kagami/history/{id}/thumbnail", srv.requireUser(http.HandlerFunc(srv.historyThumbnail)))
	mux.Handle("PUT /api/kagami/history/{id}/thumbnail", srv.requireViewer(nil, http.HandlerFunc(srv.putHistoryThumbnail)))
	mux.Handle("GET /api/kagami/preferences", srv.requireUser(http.HandlerFunc(srv.preferences)))
	mux.Handle("PUT /api/kagami/preferences/{key}", srv.requireUser(http.HandlerFunc(srv.putPreference)))
	mux.Handle("GET /api/kagami/push", srv.requireUser(http.HandlerFunc(srv.pushInfo)))
	mux.Handle("PUT /api/kagami/push/subscription", srv.requireUser(http.HandlerFunc(srv.putPushSubscription)))
	mux.Handle("DELETE /api/kagami/push/subscription", srv.requireUser(http.HandlerFunc(srv.deletePushSubscription)))
	mux.Handle("POST /api/kagami/push/test", srv.requireUser(http.HandlerFunc(srv.testPush)))
	mux.Handle("GET /api/kagami/history-settings", srv.requireUser(http.HandlerFunc(srv.historySettings)))
	mux.Handle("PUT /api/kagami/history-settings", srv.requireAdmin(http.HandlerFunc(srv.updateHistorySettings)))
	mux.Handle("GET /api/kagami/live-thumbnails", srv.requireUser(http.HandlerFunc(srv.liveThumbnails)))
	mux.Handle("GET /api/kagami/live-thumbnails/{channelId}", srv.requireUser(http.HandlerFunc(srv.liveThumbnailImage)))
	mux.Handle("GET /api/kagami/reception", srv.requireAdmin(http.HandlerFunc(srv.receptionSamples)))
	mux.Handle("GET /api/kagami/live-thumbnail-settings", srv.requireAdmin(http.HandlerFunc(srv.liveThumbnailSettings)))
	mux.Handle("PUT /api/kagami/live-thumbnail-settings", srv.requireAdmin(http.HandlerFunc(srv.updateLiveThumbnailSettings)))
	mux.Handle("GET /api/kagami/experimental", srv.requireUser(http.HandlerFunc(srv.experimental)))
	mux.Handle("PUT /api/kagami/experimental", srv.requireAdmin(http.HandlerFunc(srv.updateExperimental)))

	mux.Handle("GET /api/kagami/folders", srv.requireUser(http.HandlerFunc(srv.folders)))
	mux.Handle("POST /api/kagami/folders", srv.requireAdmin(http.HandlerFunc(srv.createFolder)))
	mux.Handle("PUT /api/kagami/folders/{id}", srv.requireAdmin(http.HandlerFunc(srv.renameFolder)))
	mux.Handle("DELETE /api/kagami/folders/{id}", srv.requireAdmin(http.HandlerFunc(srv.deleteFolder)))
	mux.Handle("PUT /api/kagami/recorded/{id}/folder", srv.requireAdmin(http.HandlerFunc(srv.putRecordedFolder)))
	mux.Handle("GET /api/kagami/rule-folders", srv.requireAdmin(http.HandlerFunc(srv.ruleFolders)))
	mux.Handle("PUT /api/kagami/rules/{id}/folder", srv.requireAdmin(http.HandlerFunc(srv.putRuleFolder)))
	mux.Handle("DELETE /api/kagami/rules/{id}/folder", srv.requireAdmin(http.HandlerFunc(srv.deleteRuleFolder)))
	mux.Handle("PUT /api/kagami/rules/order", srv.requireAdmin(http.HandlerFunc(srv.putRuleOrder)))

	mux.Handle("GET /api/kagami/clips", srv.requireUser(http.HandlerFunc(srv.listClips)))
	mux.Handle("POST /api/kagami/clips", srv.requireUser(http.HandlerFunc(srv.createClip)))
	mux.Handle("GET /api/kagami/clips/{id}", srv.requireUser(http.HandlerFunc(srv.getClip)))
	mux.Handle("PATCH /api/kagami/clips/{id}", srv.requireUser(http.HandlerFunc(srv.updateClip)))
	mux.Handle("DELETE /api/kagami/clips/{id}", srv.requireUser(http.HandlerFunc(srv.trashClip)))
	mux.Handle("PUT /api/kagami/clips/{id}/favorite", srv.requireUser(srv.setClipFavorite(true)))
	mux.Handle("DELETE /api/kagami/clips/{id}/favorite", srv.requireUser(srv.setClipFavorite(false)))
	mux.Handle("GET /api/kagami/clips/{id}/video", srv.requireUser(srv.serveClipFile(clipVideoExt, "video/mp4")))
	mux.Handle("GET /api/kagami/clips/{id}/thumbnail", srv.requireUser(srv.serveClipFile(clipThumbnailExt, "image/jpeg")))
	mux.Handle("GET /api/kagami/clips/{id}/comments", srv.requireUser(http.HandlerFunc(srv.clipComments)))

	// ゴミ箱の一覧はだれでも見られるが、録画は管理者だけ、クリップは自分が作ったものだけ（管理者は全部）を返す
	mux.Handle("GET /api/kagami/trash", srv.requireUser(http.HandlerFunc(srv.listTrash)))
	mux.Handle("POST /api/kagami/trash/clips/{id}/restore", srv.requireUser(http.HandlerFunc(srv.restoreClip)))
	mux.Handle("DELETE /api/kagami/trash/clips/{id}", srv.requireUser(http.HandlerFunc(srv.purgeClipHandler)))
	mux.Handle("POST /api/kagami/trash/{id}/restore", srv.requireAdmin(http.HandlerFunc(srv.restoreTrash)))
	mux.Handle("DELETE /api/kagami/trash/{id}", srv.requireAdmin(http.HandlerFunc(srv.purgeTrashHandler)))

	// TV の視聴用ページはログインしていないので、TV から使う API は requireViewer で通す（tv.go）
	mux.Handle("/api/epg/", srv.requireViewer(srv.tvEPGAllowed, http.HandlerFunc(srv.proxyEPG)))
	mux.Handle("/socket.io/", srv.requireUser(srv.socket))
	// セッションの一覧には他人のセッション ID が含まれうるので、外には出さない（/api/kagami/tuner を使う）
	mux.Handle("GET /api/play/sessions", http.NotFoundHandler())
	mux.Handle("POST /api/play/sessions", srv.requireViewer(nil, http.HandlerFunc(srv.createPlaySession)))
	// アンテナの調整（チャンネルを選んで受信状況を測る）はチューナーを使うので、管理者だけにする
	mux.Handle("/api/play/antenna/", srv.requireAdmin(srv.transcoder))
	mux.Handle("/api/play/", srv.requireViewer(tvPlayAllowed, srv.withoutTrashedPreview(srv.transcoder)))

	// テレビにつないだ視聴用ページ。/api/tv/* は TV が自分のトークン（Cookie）で使い、/api/kagami/tvs/* はスマホから使う
	mux.HandleFunc("POST /api/tv/pairing", srv.startTVPairing)
	mux.HandleFunc("GET /api/tv/pairing/{id}", srv.pollTVPairing)
	mux.HandleFunc("GET /api/tv/self", srv.selfTV)
	mux.HandleFunc("GET /api/tv/events", srv.selfTVEvents)
	mux.HandleFunc("POST /api/tv/report", srv.reportTV)
	// TV につないだ端末で動く kagami-tv の配布と接続（tv_agent.go）
	mux.HandleFunc("GET /api/tv/agent/manifest", srv.tvAgentManifest)
	mux.HandleFunc("GET /api/tv/agent/install.sh", srv.tvAgentInstall)
	mux.HandleFunc("GET /api/tv/agent/events", srv.tvAgentEvents)
	mux.HandleFunc("POST /api/tv/agent/off", srv.tvAgentOff)
	mux.HandleFunc("GET /api/tv/agent/{file}", srv.tvAgentBinary)
	mux.Handle("GET /api/kagami/tvs", srv.requireUser(http.HandlerFunc(srv.listTVs)))
	mux.Handle("GET /api/kagami/tvs/events", srv.requireUser(http.HandlerFunc(srv.tvEvents)))
	mux.Handle("POST /api/kagami/tvs", srv.requireAdmin(http.HandlerFunc(srv.registerTV)))
	mux.Handle("PATCH /api/kagami/tvs/{id}", srv.requireAdmin(http.HandlerFunc(srv.renameTV)))
	mux.Handle("DELETE /api/kagami/tvs/{id}", srv.requireAdmin(http.HandlerFunc(srv.deleteTV)))
	mux.Handle("POST /api/kagami/tvs/{id}/control", srv.requireUser(http.HandlerFunc(srv.controlTV)))
	mux.Handle("PUT /api/kagami/tvs/{id}/preferences/{key}", srv.requireUser(http.HandlerFunc(srv.putTVPreference)))
	mux.Handle("DELETE /api/kagami/tvs/{id}/preferences/{key}", srv.requireUser(http.HandlerFunc(srv.deleteTVPreference)))

	// ヘルスチェックは頻繁に来るので、ログに残さない
	root := http.NewServeMux()
	root.HandleFunc("GET /healthz", srv.healthz)
	root.HandleFunc("GET /internal/encoding", srv.internalEncoding)
	root.Handle("/", logRequests(sameOrigin(mux), cfg.Logger))
	return root, srv
}

// healthz は Docker のヘルスチェック用。EPGStation と transcoder（その先の Mirakurun）に届くかを返す
func (srv *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	checks := map[string]string{}
	healthy := true
	for name, u := range map[string]*url.URL{
		"epgstation": srv.cfg.EPGStationURL.JoinPath("/api/version"),
		"transcoder": srv.cfg.TranscoderURL.JoinPath("/healthz"),
	} {
		var v any
		if err := srv.getJSON(ctx, u, &v); err != nil {
			checks[name] = err.Error()
			healthy = false
		} else {
			checks[name] = "ok"
		}
	}
	status := http.StatusOK
	if !healthy {
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, status, checks)
}

func epgPath(p string) string {
	return "/api" + strings.TrimPrefix(path.Clean(p), "/api/epg")
}

func (srv *Server) proxyEPG(w http.ResponseWriter, r *http.Request) {
	p := epgPath(r.URL.Path)
	allowed, found := epgAccess(r.Method, p, userFrom(r.Context()))
	switch {
	case !found:
		writeError(w, http.StatusNotFound, "この操作は "+srv.appName()+" からは使えません")
	case !allowed:
		writeError(w, http.StatusForbidden, "この操作は管理者だけができます")
	default:
		if r.Method == http.MethodPost && p == "/api/reserves" {
			if reason := srv.reserveBlocked(r.Context()); reason != "" {
				writeError(w, http.StatusConflict, reason)
				return
			}
			reason, err := checkNewReserve(r, time.Now())
			if err != nil || reason != "" {
				writeError(w, http.StatusBadRequest, cmp.Or(reason, "予約の指定を読めません"))
				return
			}
		}
		if id, ok := reservePathID(p); ok && r.Method == http.MethodDelete {
			if code, reason := srv.checkCancelReserve(r.Context(), id, userFrom(r.Context())); code != 0 {
				writeError(w, code, reason)
				return
			}
		}
		// 録画一覧はゴミ箱の録画を除いてからページに切り出す
		if r.Method == http.MethodGet && p == "/api/recorded" {
			if trash := srv.store.Trash(); len(trash) > 0 {
				srv.listRecordedWithoutTrash(w, r, trash)
				return
			}
		}
		// ファイルの ID で読みに来ても、ゴミ箱の録画は消えたものとして扱う
		if id, ok := videoPathID(p); ok && r.Method == http.MethodGet && srv.store.IsTrashedVideoFile(id) {
			writeError(w, http.StatusNotFound, "録画はゴミ箱にあります")
			return
		}
		if id, ok := recordedPathID(p); ok {
			switch {
			// 録画の削除はゴミ箱に入れる
			case r.Method == http.MethodDelete:
				srv.trashRecorded(w, r, id)
				return
			// ゴミ箱の録画は消えたものとして扱う（マイ録画・お気に入りからも消える）
			case r.Method == http.MethodGet && srv.store.IsTrashed(id):
				writeError(w, http.StatusNotFound, "録画はゴミ箱にあります")
				return
			}
		}
		srv.epg.ServeHTTP(w, r)
	}
}

func (srv *Server) fillsSchedules(method, p string) bool {
	return srv.cfg.Programs != nil && method == http.MethodGet && p == "/api/schedules"
}

// modifyEPGResponse は EPGStation の返事を読んで、Kagami 側の記録や返事を直す。
// 予約・ルールを作ったときは作ったユーザーを記録し、ルールを消したときはフォルダの指定を消す。
// 番組表には終わった番組を足す
func (srv *Server) modifyEPGResponse(res *http.Response) error {
	req := res.Request
	switch {
	case srv.fillsSchedules(req.Method, req.URL.Path) && res.StatusCode == http.StatusOK:
		return srv.fillSchedules(res)
	case req.Method == http.MethodPost && res.StatusCode/100 == 2:
		return srv.recordOwner(res)
	case req.Method == http.MethodDelete && res.StatusCode/100 == 2:
		srv.rememberCanceled(req.URL.Path)
		srv.forgetRuleFolder(res)
	}
	return nil
}

// rememberCanceled は、EPGStation が予約の取り消しを受け付けたら覚え、除外を解除したら忘れる。
// 録画中に取り消すと録画が止まるので、それを失敗として知らせない。解除した予約はまた録画するので、失敗したら知らせる
func (srv *Server) rememberCanceled(p string) {
	if id, ok := reservePathID(p); ok {
		srv.cfg.CanceledReserves.add(id, time.Now())
	} else if id, ok := pathID(reserveSkipPath, p); ok {
		srv.cfg.CanceledReserves.remove(id)
	}
}

// recordOwner は作った予約・ルールの ID を返事から読んで、作ったユーザーを記録する
func (srv *Server) recordOwner(res *http.Response) error {
	req := res.Request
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
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	DisplayName   string     `json:"displayName"`
	AvatarVersion int64      `json:"avatarVersion"`
	Role          store.Role `json:"role"`
	CreatedAt     time.Time  `json:"createdAt"`
}

func viewOf(u store.User) userView {
	return userView{
		ID: u.ID, Name: u.Name, DisplayName: u.Shown(), AvatarVersion: avatarVersion(u),
		Role: u.Role, CreatedAt: u.CreatedAt,
	}
}

func avatarVersion(u store.User) int64 {
	if u.Avatar == nil {
		return 0
	}
	return u.Avatar.Version
}

// person はほかのユーザーにも見せてよい情報（ログイン名と権限は含めない）
type person struct {
	ID            string `json:"id"`
	DisplayName   string `json:"displayName"`
	AvatarVersion int64  `json:"avatarVersion"`
}

func (srv *Server) people(w http.ResponseWriter, _ *http.Request) {
	users := srv.store.Users()
	out := make([]person, len(users))
	for i, u := range users {
		out[i] = person{ID: u.ID, DisplayName: u.Shown(), AvatarVersion: avatarVersion(u)}
	}
	writeJSON(w, http.StatusOK, out)
}

func (srv *Server) updateProfile(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DisplayName string `json:"displayName"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	u := userFrom(r.Context())
	if err := srv.store.SetDisplayName(u.ID, body.DisplayName); err != nil {
		writeStoreError(w, err)
		return
	}
	srv.writeUser(w, u.ID)
}

func (srv *Server) writeUser(w http.ResponseWriter, id string) {
	u, _ := srv.store.User(id)
	writeJSON(w, http.StatusOK, map[string]any{"user": viewOf(u)})
}

func (srv *Server) avatarPath(userID string) string {
	// ID は store が作る 16 進数の文字列だが、念のためパスとして解釈させない
	return filepath.Join(srv.cfg.AvatarDir, filepath.Base(userID))
}

// putAvatar はアイコンを保存する。PNG と JPEG だけを受け付け、中身が画像であることを確かめる
// （SVG は同じオリジンでスクリプトを動かせてしまうので受け付けない）
func (srv *Server) putAvatar(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxAvatarBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "画像は 2MB までにしてください")
		return
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || (format != "png" && format != "jpeg") {
		writeError(w, http.StatusBadRequest, "PNG か JPEG の画像を送ってください")
		return
	}
	if cfg.Width > maxAvatarSide || cfg.Height > maxAvatarSide {
		writeError(w, http.StatusBadRequest, "画像が大きすぎます")
		return
	}
	u := userFrom(r.Context())
	if err := atomicfile.Write(srv.avatarPath(u.ID), body); err != nil {
		srv.cfg.Logger.Error("アイコンを保存できません", "err", err)
		writeError(w, http.StatusInternalServerError, "アイコンを保存できません")
		return
	}
	avatar := &store.Avatar{ContentType: "image/" + format, Version: time.Now().UnixMilli()}
	if err := srv.store.SetAvatar(u.ID, avatar); err != nil {
		writeStoreError(w, err)
		return
	}
	srv.writeUser(w, u.ID)
}

func (srv *Server) deleteAvatar(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	if err := srv.store.SetAvatar(u.ID, nil); err != nil {
		writeStoreError(w, err)
		return
	}
	if err := os.Remove(srv.avatarPath(u.ID)); err != nil && !errors.Is(err, os.ErrNotExist) {
		srv.cfg.Logger.Warn("アイコンを消せません", "err", err)
	}
	srv.writeUser(w, u.ID)
}

func (srv *Server) avatar(w http.ResponseWriter, r *http.Request) {
	u, ok := srv.store.User(r.PathValue("id"))
	if !ok || u.Avatar == nil {
		writeError(w, http.StatusNotFound, "アイコンがありません")
		return
	}
	b, err := os.ReadFile(srv.avatarPath(u.ID))
	if err != nil {
		writeError(w, http.StatusNotFound, "アイコンがありません")
		return
	}
	w.Header().Set("Content-Type", u.Avatar.ContentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// URL に更新時刻を付けて読むので、長くキャッシュしてよい
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	_, _ = w.Write(b)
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
	srv.startSession(w, r, u)
}

func (srv *Server) login(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if !readJSON(w, r, &c) {
		return
	}
	client := clientIP(r)
	if !srv.logins.begin(client, time.Now()) {
		srv.cfg.Logger.Warn("ログインの失敗が続いたので断りました", "client", client)
		writeError(w, http.StatusTooManyRequests, "ログインの失敗が続いています。5 分ほど待ってからやり直してください")
		return
	}
	u, err := srv.store.Authenticate(c.Name, c.Password)
	if err != nil {
		// 総当たりを遅くする（回数は loginLimiter で止める）
		time.Sleep(time.Second)
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	srv.logins.succeeded(client)
	srv.startSession(w, r, u)
}

func (srv *Server) startSession(w http.ResponseWriter, r *http.Request, u store.User) {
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
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]any{"user": viewOf(u)})
}

func (srv *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		_ = srv.store.DeleteSession(c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode})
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
	srv.startSession(w, r, u)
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
	id := r.PathValue("id")
	if err := srv.store.DeleteUser(id); err != nil {
		writeStoreError(w, err)
		return
	}
	// アイコンの画像も消す（ID は使い回さないので、残っても読まれないが、ファイルが増え続ける）
	if srv.cfg.AvatarDir != "" {
		if err := os.Remove(srv.avatarPath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
			srv.cfg.Logger.Warn("アイコンを消せません", "err", err)
		}
	}
	// 視聴履歴はその人だけのものなので、サムネイルも消す
	if srv.cfg.HistoryDir != "" {
		if err := os.RemoveAll(srv.historyUserDir(id)); err != nil {
			srv.cfg.Logger.Warn("視聴履歴のサムネイルを消せません", "err", err)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (srv *Server) owners(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, srv.store.Owners())
}

// tuner はチューナーを今誰が使っているか（視聴と録画）を返す
func (srv *Server) tuner(w http.ResponseWriter, r *http.Request) {
	type viewer struct {
		UserID    string `json:"userId"`
		ChannelID int64  `json:"channelId"`
	}
	res := struct {
		Viewers    []viewer        `json:"viewers"`
		Recordings []recordingItem `json:"recordings"`
	}{Viewers: []viewer{}, Recordings: []recordingItem{}}

	sessions, err := srv.liveSessions(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "transcoder に接続できません")
		return
	}
	// 開いているだけでなく、そのチャンネルをチューナーが受信しているときだけ視聴中とする
	var tuners struct {
		Channels []int64 `json:"channels"`
	}
	if err := srv.getJSON(r.Context(), srv.cfg.TranscoderURL.JoinPath("/api/play/tuners"), &tuners); err != nil {
		// Mirakurun に聞けないときは、受信していると確かめられないので視聴者は出さない（録画中は出す）
		srv.cfg.Logger.Warn("チューナーの状態を取得できません", "err", err)
	}
	for _, s := range sessions {
		if slices.Contains(tuners.Channels, s.Source.ChannelID) {
			res.Viewers = append(res.Viewers, viewer{UserID: s.Viewer, ChannelID: s.Source.ChannelID})
		}
	}

	recs, err := srv.recordings(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "EPGStation に接続できません")
		return
	}
	res.Recordings = append(res.Recordings, recs...)
	writeJSON(w, http.StatusOK, res)
}

type playSession struct {
	Viewer string `json:"viewer"`
	Status string `json:"status"`
	Source struct {
		Kind      string `json:"kind"`
		ChannelID int64  `json:"channelId"`
		Ambient   bool   `json:"ambient"`
	} `json:"source"`
}

// liveSessions はだれかが選んで見ているライブ（チューナーを使う視聴）。
// トップページで流しているだけのものと、チューナーを取れずに失敗したものは除く
func (srv *Server) liveSessions(ctx context.Context) ([]playSession, error) {
	var sessions []playSession
	if err := srv.getJSON(ctx, srv.cfg.TranscoderURL.JoinPath("/api/play/sessions"), &sessions); err != nil {
		return nil, err
	}
	live := sessions[:0]
	for _, s := range sessions {
		if s.Source.Kind == "live" && !s.Source.Ambient && s.Status != "error" {
			live = append(live, s)
		}
	}
	return live, nil
}

type recordingItem struct {
	Name      string `json:"name"`
	ChannelID int64  `json:"channelId"`
	EndAt     int64  `json:"endAt"`
}

func (srv *Server) recordings(ctx context.Context) ([]recordingItem, error) {
	var recs struct {
		Records []recordingItem `json:"records"`
	}
	u := srv.cfg.EPGStationURL.JoinPath("/api/recording")
	u.RawQuery = "isHalfWidth=true"
	if err := srv.getJSON(ctx, u, &recs); err != nil {
		return nil, err
	}
	return recs.Records, nil
}

// homeChannel がチャンネルを選んだ理由（/api/kagami/home の reason）
const (
	homeViewing   = "viewing"
	homeRecording = "recording"
	homeLast      = "last"
	homeDefault   = "default"
	homeNone      = "none"
)

// homeChannel はトップページで流すチャンネルを決める。だれかが見ているチャンネル、録画中のチャンネル、
// 最後に見られたチャンネル、最初のチャンネルの順に選ぶ。全員に同じものを返すので、チューナーを取り合わない
func (srv *Server) homeChannel(ctx context.Context) (int64, string, error) {
	sessions, err := srv.liveSessions(ctx)
	if err != nil {
		return 0, "", fmt.Errorf("transcoder に接続できません: %w", err)
	}
	if ch := mostWatched(sessions); ch != 0 {
		return ch, homeViewing, nil
	}
	recs, err := srv.recordings(ctx)
	if err != nil {
		return 0, "", fmt.Errorf("EPGStation に接続できません: %w", err)
	}
	if len(recs) > 0 {
		return recs[0].ChannelID, homeRecording, nil
	}
	if ch := srv.store.LastLiveChannel(); ch != 0 {
		return ch, homeLast, nil
	}
	var channels []struct {
		ID   int64 `json:"id"`
		Type int   `json:"type"`
	}
	if err := srv.getJSON(ctx, srv.cfg.EPGStationURL.JoinPath("/api/channels"), &channels); err != nil {
		return 0, "", fmt.Errorf("EPGStation に接続できません: %w", err)
	}
	// 並びの先頭のテレビサービス（同じ物理チャンネルではサービス ID の小さい本チャンネルが先に来る）
	for _, c := range channels {
		if c.Type == 1 {
			return c.ID, homeDefault, nil
		}
	}
	return 0, homeNone, nil
}

func (srv *Server) home(w http.ResponseWriter, r *http.Request) {
	ch, reason, err := srv.homeChannel(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"channelId": ch, "reason": reason})
}

// mostWatched は視聴者が一番多いチャンネル。同じ数なら ID の小さいほう（結果を安定させる）
func mostWatched(sessions []playSession) int64 {
	counts := map[int64]int{}
	for _, s := range sessions {
		counts[s.Source.ChannelID]++
	}
	var best int64
	for ch, n := range counts {
		if best == 0 || n > counts[best] || (n == counts[best] && ch < best) {
			best = ch
		}
	}
	return best
}

// createPlaySession は視聴を始めるときに、そのチャンネルをトップページの候補として覚えてから転送する
func (srv *Server) createPlaySession(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil {
		writeError(w, http.StatusBadRequest, "リクエストの形が正しくありません")
		return
	}
	var req struct {
		Source struct {
			Kind        string `json:"kind"`
			ChannelID   int64  `json:"channelId"`
			VideoFileID int64  `json:"videoFileId"`
			Ambient     bool   `json:"ambient"`
		} `json:"source"`
	}
	parsed := json.Unmarshal(body, &req) == nil
	if parsed && req.Source.VideoFileID > 0 && srv.store.IsTrashedVideoFile(req.Source.VideoFileID) {
		writeError(w, http.StatusNotFound, "録画はゴミ箱にあります")
		return
	}
	if parsed && req.Source.Kind == "live" && !req.Source.Ambient && req.Source.ChannelID > 0 {
		if err := srv.store.SetLastLiveChannel(req.Source.ChannelID); err != nil {
			srv.cfg.Logger.Warn("最後に見たチャンネルを保存できません", "err", err)
		}
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	srv.transcoder.ServeHTTP(w, r)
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
		return &httpStatusError{Code: res.StatusCode, Status: res.Status}
	}
	return json.NewDecoder(res.Body).Decode(v)
}

// httpStatusError は getJSON が 200 以外の返事を受け取ったときのエラー。メッセージは res.Status（"404 Not Found" など）
type httpStatusError struct {
	Code   int
	Status string
}

func (e *httpStatusError) Error() string { return e.Status }

// isNotFound は getJSON のエラーが 404 なら true
func isNotFound(err error) bool {
	var se *httpStatusError
	return errors.As(err, &se) && se.Code == http.StatusNotFound
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	return readJSONLimit(w, r, v, 4096)
}

// readJSONLimit は、本文が limit バイトまでのリクエストを読む
func readJSONLimit(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "リクエストの形が正しくありません")
		return false
	}
	return true
}

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrFolderNotFound), errors.Is(err, store.ErrTVNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrNameTaken), errors.Is(err, store.ErrLastAdmin), errors.Is(err, store.ErrAlreadySetup),
		errors.Is(err, store.ErrFolderNameTaken):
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
