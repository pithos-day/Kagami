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
)

// Previewer は再生バーにカーソルを合わせたときの縮小画像を作る
type Previewer interface {
	Recorded(ctx context.Context, videoFileID int64, position float64) ([]byte, error)
	Live(ctx context.Context, key string, at time.Time) ([]byte, error)
}

// NewPreviewHandler は /api/play/preview/* を返す。だれでも見られる（server がログインを確かめる）
func NewPreviewHandler(p Previewer, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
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
