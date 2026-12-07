package api

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
)

// クリップのエディタで、ライブで見た区間を見るためのもの。
// 区間のセグメントだけを並べた終わりのあるプレイリストにするので、ライブの最新に引っぱられず、Safari でもそのまま再生できる

// windowMaxSpan は 1 回に返す区間の長さの上限（エディタは 3 分を見る）
const windowMaxSpan = 10 * time.Minute

var windowSegment = regexp.MustCompile(`^\d+\.ts$`)

// Window はライブで見た区間のセグメント（timeshift.Store）
type Window interface {
	Window(key string, from, to time.Time) []timeshift.Segment
	SegmentPath(key, name string) (string, bool)
}

type windowSegmentView struct {
	// At は放送時刻（Unix ミリ秒）、Duration は長さ（秒）
	At       int64   `json:"at"`
	Duration float64 `json:"duration"`
	// Gap は前のセグメントとつながっていない
	Gap bool `json:"gap,omitempty"`
}

// NewWindowHandler は /api/play/window/* を返す。だれでも見られる（server がログインを確かめる）。
// クエリはどれも quality・audio（いま見ている画質と音声。タイムシフトのキーになる）
//
//	GET /api/play/window/{channelId}?from&to        from〜to（Unix ミリ秒）にかかるセグメントの放送時刻と長さ
//	GET /api/play/window/{channelId}/index.m3u8?from&to  同じセグメントのプレイリスト
//	GET /api/play/window/{channelId}/{seq}.ts       セグメント
func NewWindowHandler(ts Window) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/play/window/{channelId}", func(w http.ResponseWriter, r *http.Request) {
		key, from, to, ok := windowQuery(w, r, true)
		if !ok {
			return
		}
		segs := ts.Window(key, from, to)
		out := make([]windowSegmentView, len(segs))
		for i, s := range segs {
			out[i] = windowSegmentView{At: s.Start.UnixMilli(), Duration: s.Duration, Gap: s.Discontinuity}
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]any{"segments": out})
	})
	mux.HandleFunc("GET /api/play/window/{channelId}/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		key, from, to, ok := windowQuery(w, r, true)
		if !ok {
			return
		}
		segs := ts.Window(key, from, to)
		if len(segs) == 0 {
			writeError(w, http.StatusNotFound, "この時間のセグメントが残っていません")
			return
		}
		// セグメントの URL にも画質と音声を付ける（相対パス）
		q := url.Values{"quality": {r.URL.Query().Get("quality")}, "audio": {r.URL.Query().Get("audio")}}.Encode()
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(timeshift.WindowPlaylist(segs, func(name string) string { return name + "?" + q }))
	})
	mux.HandleFunc("GET /api/play/window/{channelId}/{file}", func(w http.ResponseWriter, r *http.Request) {
		file := r.PathValue("file")
		key, _, _, ok := windowQuery(w, r, false)
		if !ok {
			return
		}
		if !windowSegment.MatchString(file) {
			http.NotFound(w, r)
			return
		}
		path, found := ts.SegmentPath(key, file)
		if !found {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "video/mp2t")
		w.Header().Set("Cache-Control", "private, max-age=86400, immutable")
		http.ServeFile(w, r, path)
	})
	return mux
}

// windowQuery はチャンネル・画質・音声からタイムシフトのキーを作り、withRange なら from〜to も読む
func windowQuery(w http.ResponseWriter, r *http.Request, withRange bool) (string, time.Time, time.Time, bool) {
	q := r.URL.Query()
	id, err := strconv.ParseInt(r.PathValue("channelId"), 10, 64)
	src := media.Source{Kind: media.Live, ChannelID: id, Audio: media.Audio(q.Get("audio"))}
	if err != nil || src.Validate() != nil || q.Get("quality") == "" {
		writeError(w, http.StatusBadRequest, "チャンネル・画質・音声の指定が正しくありません")
		return "", time.Time{}, time.Time{}, false
	}
	key, _ := src.ShareKey(q.Get("quality"))
	if !withRange {
		return key, time.Time{}, time.Time{}, true
	}
	from, ferr := strconv.ParseInt(q.Get("from"), 10, 64)
	to, terr := strconv.ParseInt(q.Get("to"), 10, 64)
	if ferr != nil || terr != nil || to <= from || time.Duration(to-from)*time.Millisecond > windowMaxSpan {
		writeError(w, http.StatusBadRequest, "時間の指定が正しくありません")
		return "", time.Time{}, time.Time{}, false
	}
	return key, time.UnixMilli(from), time.UnixMilli(to), true
}
