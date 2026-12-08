package api

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/cmsignal"
	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
)

// CM を見分けるための手がかり（試験的な機能）。/api/play/ の外に置き、server だけが呼ぶ
// （server が試験的な機能を有効にしているかを確かめてから転送する。/api/play/ はログインしただれでも届く）

// cmLiveMaxSpan は、ライブで 1 回に聞ける区間の長さの上限（巻き戻せる 3 時間と少し）
const cmLiveMaxSpan = 3*time.Hour + 30*time.Minute

// CMRecorded は録画ファイルの手がかり（cmsignal.Recorded）
type CMRecorded interface {
	Get(ctx context.Context, videoFileID, channelID int64, title string) (cmsignal.State, cmsignal.Signals, string)
}

// CMLive はライブの手がかり（cmsignal.Live）
type CMLive interface {
	Get(key string, channelID int64, from, to time.Time) cmsignal.LiveSignals
}

// NewCMHandler は /cm/* を返す。
//
//	GET /cm/recorded/{videoFileId}?channelId&title       録画ファイルの手がかり（時刻はファイルの先頭からの秒数）
//	GET /cm/live/{channelId}?quality&audio&from&to       ライブで見た区間の手がかり（時刻は Unix ミリ秒）
func NewCMHandler(rec CMRecorded, live CMLive) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /cm/recorded/{videoFileId}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("videoFileId"), 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "videoFileId が正しくありません")
			return
		}
		// channelId は局のウォーターマークの型を選ぶのに使い（なければ見ない）、
		// title（番組名）は型のない局で型を覚えるのに使う
		channelID, _ := strconv.ParseInt(r.URL.Query().Get("channelId"), 10, 64)
		state, signals, msg := rec.Get(r.Context(), id, max(channelID, 0), r.URL.Query().Get("title"))
		w.Header().Set("Cache-Control", "no-store")
		switch state {
		case cmsignal.Ready:
			writeJSON(w, http.StatusOK, map[string]any{"state": state, "silences": signals.Silences, "cuts": signals.Cuts,
				"logo": orEmpty(signals.Logo), "watermark": orEmpty(signals.Watermark)})
		case cmsignal.Failed:
			writeJSON(w, http.StatusOK, map[string]any{"state": state, "error": msg})
		default:
			writeJSON(w, http.StatusOK, map[string]any{"state": state})
		}
	})
	mux.HandleFunc("GET /cm/live/{channelId}", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		id, err := strconv.ParseInt(r.PathValue("channelId"), 10, 64)
		src := media.Source{Kind: media.Live, ChannelID: id, Audio: media.Audio(q.Get("audio"))}
		if err != nil || src.Validate() != nil || q.Get("quality") == "" {
			writeError(w, http.StatusBadRequest, "チャンネル・画質・音声の指定が正しくありません")
			return
		}
		from, ferr := strconv.ParseInt(q.Get("from"), 10, 64)
		to, terr := strconv.ParseInt(q.Get("to"), 10, 64)
		if ferr != nil || terr != nil || to <= from || time.Duration(to-from)*time.Millisecond > cmLiveMaxSpan {
			writeError(w, http.StatusBadRequest, "時間の指定が正しくありません")
			return
		}
		key, _ := src.ShareKey(q.Get("quality"))
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, live.Get(key, id, time.UnixMilli(from), time.UnixMilli(to)))
	})
	return mux
}

// orEmpty は、ロゴや型が見つからなかったときも null ではなく空の配列で返すため
func orEmpty(v []float32) []float32 {
	if v == nil {
		return []float32{}
	}
	return v
}
