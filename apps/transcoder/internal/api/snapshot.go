package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
)

// SnapshotFunc は channelID のいまの映像を JPEG にして、受信状況と一緒に返す。spare は取ったあとも空けておくチューナーの数
type SnapshotFunc func(ctx context.Context, channelID int64, spare int) ([]byte, media.Reception, error)

// サムネイルを取ったときの受信状況を返すヘッダー。取れなかったとき（502）にも、分かった分を付ける
const (
	// 受信したチューナーの名前（URL エンコードする）
	SnapshotTunerHeader = "X-Kagami-Tuner"
	// チューナーの C/N（dB）。読めなければ付けない
	SnapshotCNHeader = "X-Kagami-CN"
	// 受け取った TS のパケット数と、欠け・エラーの数
	SnapshotPacketsHeader = "X-Kagami-Packets"
	SnapshotErrorsHeader  = "X-Kagami-Errors"
)

func setReception(h http.Header, r media.Reception) {
	if r.Tuner != "" {
		h.Set(SnapshotTunerHeader, url.QueryEscape(r.Tuner))
	}
	if r.CN != nil {
		h.Set(SnapshotCNHeader, strconv.FormatFloat(*r.CN, 'f', 2, 64))
	}
	h.Set(SnapshotPacketsHeader, strconv.FormatInt(r.Packets, 10))
	h.Set(SnapshotErrorsHeader, strconv.FormatInt(r.Errors, 10))
}

// NewSnapshotHandler は放送中の番組のサムネイルを 1 枚作って返す（GET /snapshot/{channelId}?spare=1）。
// 呼ぶたびにチューナーを使うので /api/play/ の外に置き、server は転送しない（server が自分で順に呼ぶ）。
// チューナーを使えなければ 503（少し待てば取れる）、取れなければ 502。受信状況はヘッダーで返す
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
		b, rec, err := take(r.Context(), id, spare)
		switch {
		case errors.Is(err, media.ErrSnapshotBusy):
			writeError(w, http.StatusServiceUnavailable, err.Error())
		case err != nil:
			logger.Debug("サムネイルを取れません", "channelId", id, "err", err)
			setReception(w.Header(), rec)
			writeError(w, http.StatusBadGateway, "サムネイルを取れません")
		default:
			setReception(w.Header(), rec)
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("Content-Length", strconv.Itoa(len(b)))
			_, _ = w.Write(b)
		}
	})
}
