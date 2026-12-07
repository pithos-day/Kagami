package api

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
	"github.com/pithos-day/kagami/apps/transcoder/internal/storyboard"
)

// Previewer は再生バーにカーソルを合わせたときの縮小画像を作る
type Previewer interface {
	Recorded(ctx context.Context, videoFileID int64, position float64) ([]byte, error)
	Live(ctx context.Context, key string, at time.Time) ([]byte, error)
}

// Storyboards は録画の全体を何枚かにまとめたスプライト画像。nil なら使わない
type Storyboards interface {
	Get(ctx context.Context, videoFileID int64) (storyboard.State, *storyboard.Manifest)
	// Ready は作り終えていれば返す（作り始めない）
	Ready(videoFileID int64) (*storyboard.Manifest, bool)
	Sheet(videoFileID int64, n int) (string, bool)
}

// NewPreviewHandler は /api/play/preview/* を返す。だれでも見られる（server がログインを確かめる）
func NewPreviewHandler(p Previewer, sb Storyboards, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	// 録画のスプライト画像の並び。まだなければ作り始めて pending を返す（画面はそれまで 1 枚ずつの画像を使う）。
	// ?peek=1 なら作り始めず、できていなければ unavailable を返す（server がサムネイルの候補を選ぶときに使う）
	mux.HandleFunc("GET /api/play/preview/recorded/{videoFileId}/storyboard", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("videoFileId"), 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "録画の指定が正しくありません")
			return
		}
		state, m := storyboard.Unavailable, (*storyboard.Manifest)(nil)
		switch {
		case sb == nil:
		case r.URL.Query().Get("peek") == "1":
			if ready, ok := sb.Ready(id); ok {
				state, m = storyboard.Ready, ready
			}
		default:
			state, m = sb.Get(r.Context(), id)
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, struct {
			State storyboard.State `json:"state"`
			*storyboard.Manifest
		}{state, m})
	})
	// n 枚目のスプライト画像
	mux.HandleFunc("GET /api/play/preview/recorded/{videoFileId}/storyboard/{sheet}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("videoFileId"), 10, 64)
		n, nerr := strconv.Atoi(r.PathValue("sheet"))
		if err != nil || nerr != nil || sb == nil {
			writeError(w, http.StatusNotFound, media.ErrNoPreview.Error())
			return
		}
		path, ok := sb.Sheet(id, n)
		if !ok {
			writeError(w, http.StatusNotFound, media.ErrNoPreview.Error())
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		// 作り直しても同じ画像になる
		w.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeFile(w, r, path)
	})
	// 録画ファイル（TS か mp4）の position 秒
	mux.HandleFunc("GET /api/play/preview/recorded/{videoFileId}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("videoFileId"), 10, 64)
		position, perr := strconv.ParseFloat(r.URL.Query().Get("position"), 64)
		if err != nil || id <= 0 || perr != nil || position < 0 || math.IsInf(position, 0) || math.IsNaN(position) {
			writeError(w, http.StatusBadRequest, "録画と位置の指定が正しくありません")
			return
		}
		writeImage(w, r, logger)(p.Recorded(r.Context(), id, position))
	})
	// ライブで見た区間の、放送時刻 at（Unix ミリ秒）。画質と音声はいま見ているもの（タイムシフトのキーになる）
	mux.HandleFunc("GET /api/play/preview/live/{channelId}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("channelId"), 10, 64)
		at, aerr := strconv.ParseInt(r.URL.Query().Get("at"), 10, 64)
		src := media.Source{Kind: media.Live, ChannelID: id, Audio: media.Audio(r.URL.Query().Get("audio"))}
		quality := r.URL.Query().Get("quality")
		if err != nil || aerr != nil || src.Validate() != nil || quality == "" {
			writeError(w, http.StatusBadRequest, "チャンネルと時刻の指定が正しくありません")
			return
		}
		key, _ := src.ShareKey(quality)
		writeImage(w, r, logger)(p.Live(r.Context(), key, time.UnixMilli(at)))
	})
	return mux
}

func writeImage(w http.ResponseWriter, r *http.Request, logger *slog.Logger) func([]byte, error) {
	return func(b []byte, err error) {
		switch {
		case err == nil:
			w.Header().Set("Content-Type", "image/jpeg")
			// 同じ位置の画像は変わらない
			w.Header().Set("Cache-Control", "private, max-age=3600")
			_, _ = w.Write(b)
		case r.Context().Err() != nil:
			// カーソルが動いて、ブラウザが読むのをやめた
		case errors.Is(err, media.ErrNoPreview):
			writeError(w, http.StatusNotFound, err.Error())
		default:
			logger.Debug("再生バーの画像を作れません", "path", r.URL.Path, "err", err)
			writeError(w, http.StatusNotFound, media.ErrNoPreview.Error())
		}
	}
}
