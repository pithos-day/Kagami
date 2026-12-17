// Package api は /api/play/* の HTTP API。
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/antenna"
	"github.com/pithos-day/kagami/apps/transcoder/internal/datacast"
	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
	"github.com/pithos-day/kagami/apps/transcoder/internal/session"
)

type Sessions interface {
	Create(src media.Source, q media.Quality, viewer string) string
	List() []session.Info
	Heartbeat(id string) (session.State, error)
	Dir(id string) (string, error)
	// LiveKey はライブのセッションなら、タイムシフトのキーを返す
	LiveKey(id string) (string, bool, error)
	// Datacast はライブのセッションのデータ放送のパケットの配り先。録画なら nil
	Datacast(id string) (*datacast.Hub, error)
	Delete(id string) error
}

// Timeshift はライブの、見た区間を残したプレイリストとセグメント
type Timeshift interface {
	// skip なら古い部分を省いた差分（EXT-X-SKIP）にする
	Playlist(key string, skip bool) ([]byte, bool)
	SegmentPath(key, name string) (string, bool)
}

// Antenna はアンテナの調整のための、チャンネルの受信状況の測定
type Antenna interface {
	Poll(channelID int64) antenna.State
	Stop(channelID int64)
}

// playlistWait はライブのプレイリストができるまで待つ時間（変換の準備ができた直後は、まだ取り込まれていないことがある）
const playlistWait = 3 * time.Second

type createRequest struct {
	Source  media.Source `json:"source"`
	Quality string       `json:"quality"`
}

type sessionResponse struct {
	SessionID   string `json:"sessionId"`
	PlaylistURL string `json:"playlistUrl"`
	session.State
}

// ViewerHeader は視聴者の名前。Kagami の server がログイン中のユーザー名を付ける
const ViewerHeader = "X-Kagami-Viewer"

// 配信してよいファイル名。パスの外を読ませないよう、ffmpeg が書く名前だけを通す
var hlsFile = regexp.MustCompile(`^(index\.m3u8|seg\d+\.ts|\d+\.ts)$`)

// TunersFunc は Mirakurun のチューナーの状態を返す。channelID があれば、そのチャンネルを受信できるチューナーだけを数える
type TunersFunc func(ctx context.Context, channelID int64) (media.Tuners, error)

func NewHandler(s Sessions, qualities media.QualityList, tuners TunersFunc, ts Timeshift, probe Antenna, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()

	// アンテナの調整。チャンネルの受信状況を返し、まだ測っていなければ測り始める。
	// 画面は 1 秒ごとに呼び、聞かれなくなったらやめる。管理者だけが使える（server が確かめる）
	mux.HandleFunc("GET /api/play/antenna/{channelId}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := antennaChannelID(w, r)
		if !ok {
			return
		}
		writeJSON(w, http.StatusOK, probe.Poll(id))
	})
	mux.HandleFunc("DELETE /api/play/antenna/{channelId}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := antennaChannelID(w, r)
		if !ok {
			return
		}
		probe.Stop(id)
		w.WriteHeader(http.StatusNoContent)
	})

	// Docker のヘルスチェック用。Mirakurun に届かなければ変換できないので unhealthy にする
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if _, err := tuners(r.Context(), 0); err != nil {
			writeError(w, http.StatusServiceUnavailable, "Mirakurun に接続できません: "+err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// チューナーの数と空き。server がトップページの再生を流し続けてよいか決めるのに使う。
	// ?channelId= を付けると、そのチャンネルを受信できるチューナーだけを数える（地上波の空きで BS は見られない）
	mux.HandleFunc("GET /api/play/tuners", func(w http.ResponseWriter, r *http.Request) {
		var channelID int64
		if v := r.URL.Query().Get("channelId"); v != "" {
			id, err := strconv.ParseInt(v, 10, 64)
			if err != nil || id <= 0 {
				writeError(w, http.StatusBadRequest, "channelId が正しくありません")
				return
			}
			channelID = id
		}
		t, err := tuners(r.Context(), channelID)
		if err != nil {
			writeError(w, http.StatusBadGateway, "Mirakurun に接続できません")
			return
		}
		writeJSON(w, http.StatusOK, t)
	})

	mux.HandleFunc("GET /api/play/qualities", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"qualities": qualities, "default": media.DefaultQuality})
	})

	mux.HandleFunc("POST /api/play/sessions", func(w http.ResponseWriter, r *http.Request) {
		var req createRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "リクエストの形が正しくありません")
			return
		}
		if err := req.Source.Validate(); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if req.Quality == "" {
			req.Quality = media.DefaultQuality
		}
		q, ok := qualities.Find(req.Quality)
		if !ok {
			writeError(w, http.StatusBadRequest, "画質が正しくありません: "+req.Quality)
			return
		}
		id := s.Create(req.Source, q, r.Header.Get(ViewerHeader))
		state, _ := s.Heartbeat(id)
		writeJSON(w, http.StatusCreated, sessionResponse{SessionID: id, PlaylistURL: playlistURL(id), State: state})
	})

	// 視聴中のセッションの一覧。server がチューナーの使用状況を表示するのに使う
	mux.HandleFunc("GET /api/play/sessions", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, s.List())
	})

	// 状態の確認と延長を兼ねる。プレイヤーは定期的に呼び、error になったら理由を表示する
	mux.HandleFunc("POST /api/play/sessions/{id}/heartbeat", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		state, err := s.Heartbeat(id)
		if err != nil {
			writeNotFound(w, err)
			return
		}
		writeJSON(w, http.StatusOK, sessionResponse{SessionID: id, PlaylistURL: playlistURL(id), State: state})
	})

	mux.HandleFunc("DELETE /api/play/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := s.Delete(r.PathValue("id")); err != nil {
			writeNotFound(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	// データ放送（BML）の表示に要るパケットだけの TS を流し続ける。ブラウザの web-bml が読む。
	// 変換が終わるか差し替わると終わるので、見続けるならもう一度つなぐ
	mux.HandleFunc("GET /api/play/sessions/{id}/datacast", func(w http.ResponseWriter, r *http.Request) {
		hub, err := s.Datacast(r.PathValue("id"))
		if err != nil {
			writeNotFound(w, err)
			return
		}
		if hub == nil {
			writeError(w, http.StatusNotFound, "データ放送はライブでだけ見られます")
			return
		}
		serveDatacast(w, r, hub)
	})

	mux.HandleFunc("GET /api/play/sessions/{id}/hls/{file}", func(w http.ResponseWriter, r *http.Request) {
		file := r.PathValue("file")
		if !hlsFile.MatchString(file) {
			http.NotFound(w, r)
			return
		}
		id := r.PathValue("id")
		if key, live, err := s.LiveKey(id); err != nil {
			writeNotFound(w, err)
			return
		} else if live && ts != nil {
			serveTimeshift(w, r, ts, key, file)
			return
		}
		dir, err := s.Dir(id)
		if err != nil {
			writeNotFound(w, err)
			return
		}
		// iOS のネイティブ再生は Content-Type を見るので明示する
		switch filepath.Ext(file) {
		case ".m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			w.Header().Set("Cache-Control", "no-cache")
		case ".ts":
			w.Header().Set("Content-Type", "video/mp2t")
		}
		http.ServeFile(w, r, filepath.Join(dir, file))
	})

	return logRequests(mux, logger)
}

// serveDatacast は配り先から受け取ったパケットを、届くたびに書いて送り出す
func serveDatacast(w http.ResponseWriter, r *http.Request, hub *datacast.Hub) {
	ch, cancel := hub.Subscribe()
	defer cancel()
	// 圧縮されない種類にする（proxy の encode が溜め込まないように）
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	_ = rc.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case b, ok := <-ch:
			if !ok {
				return
			}
			if _, err := w.Write(b); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		}
	}
}

// serveTimeshift はライブを、見た区間を残したアーカイブから配る
func serveTimeshift(w http.ResponseWriter, r *http.Request, ts Timeshift, key, file string) {
	if file == media.PlaylistName {
		deadline := time.Now().Add(playlistWait)
		for {
			// hls.js は前のプレイリストが新しいうちは _HLS_skip=YES（日付範囲も省くなら v2）で差分を求める
			if b, ok := ts.Playlist(key, r.URL.Query().Get("_HLS_skip") != ""); ok {
				w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
				w.Header().Set("Cache-Control", "no-cache")
				_, _ = w.Write(b)
				return
			}
			if time.Now().After(deadline) || r.Context().Err() != nil {
				http.NotFound(w, r)
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	path, ok := ts.SegmentPath(key, file)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "video/mp2t")
	// セグメントの中身は変わらない
	w.Header().Set("Cache-Control", "private, max-age=86400, immutable")
	http.ServeFile(w, r, path)
}

func playlistURL(id string) string {
	return "/api/play/sessions/" + id + "/hls/" + media.PlaylistName
}

// antennaChannelID はパスのチャンネル（channelId）。正しくなければ断る
func antennaChannelID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("channelId"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "チャンネルが正しくありません")
		return 0, false
	}
	return id, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeNotFound(w http.ResponseWriter, err error) {
	if errors.Is(err, session.ErrNotFound) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}

func logRequests(next http.Handler, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// セグメントの取得は数秒ごとに来るので記録しない
		if r.Method != http.MethodGet {
			logger.Debug("request", "method", r.Method, "path", r.URL.Path)
		}
		next.ServeHTTP(w, r)
	})
}
