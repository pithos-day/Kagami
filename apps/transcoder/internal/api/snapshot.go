package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
)

// SnapshotFunc は channelID のいまの映像を JPEG にする。spare は取ったあとも空けておくチューナーの数
type SnapshotFunc func(ctx context.Context, channelID int64, spare int) ([]byte, error)

// NewSnapshotHandler は放送中の番組のサムネイルを 1 枚作って返す（GET /snapshot/{channelId}?spare=1）。
// 呼ぶたびにチューナーを使うので /api/play/ の外に置き、server は転送しない（server が自分で順に呼ぶ）。
// チューナーを使えなければ 503（少し待てば取れる）、取れなければ 502
func NewSnapshotHandler(take SnapshotFunc, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("channelId"), 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "channelId が正しくありません")
			return
		}
		spare := 0
		if v := r.URL.Query().Get("spare"); v != "" {
			if spare, err = strconv.Atoi(v); err != nil || spare < 0 {
				writeError(w, http.StatusBadRequest, "spare が正しくありません")
				return
			}
		}
		b, err := take(r.Context(), id, spare)
		switch {
		case errors.Is(err, media.ErrSnapshotBusy):
			writeError(w, http.StatusServiceUnavailable, err.Error())
		case err != nil:
			logger.Debug("サムネイルを取れません", "channelId", id, "err", err)
			writeError(w, http.StatusBadGateway, "サムネイルを取れません")
		default:
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("Content-Length", strconv.Itoa(len(b)))
			_, _ = w.Write(b)
		}
	})
}
