package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/cmlibrary"
	"github.com/pithos-day/kagami/apps/transcoder/internal/cmsignal"
	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
)

// CM を見分けるための手がかり。/api/play/ の外に置き、server だけが呼ぶ
// （server が権限とチャンネルを確かめてから転送する。/api/play/ はログインしただれでも届く）

// cmLiveMaxSpan は、ライブで 1 回に聞ける区間の長さの上限（巻き戻せる 3 時間と少し）
const cmLiveMaxSpan = 3*time.Hour + 30*time.Minute

// CMRecorded は録画ファイルの手がかり（cmsignal.Recorded）。録画を開いただけでは解析しない（CM を集めるときに解析する）
type CMRecorded interface {
	Peek(videoFileID, channelID int64) (cmsignal.State, cmsignal.Signals, string)
}

// CMLive はライブの CM の区間（cmlibrary.LiveDetector）
type CMLive interface {
	Get(key string, from, to time.Time, filter cmlibrary.LiveFilter) cmlibrary.LiveCM
	// Changed は区間が変わったかもしれないときに閉じる
	Changed() <-chan struct{}
}

// NewCMHandler は /cm/* を返す。
//
//	GET /cm/recorded/{videoFileId}?channelId             録画ファイルの手がかり（時刻はファイルの先頭からの秒数）。
//	                                                     server は呼ばない（区間は下の ranges で返す）
//	GET /cm/recorded/{videoFileId}/ranges?channelId&duration&lateStart
//	                                                     録画ファイルの CM の区間（見分け方 E。duration がなければ state だけ）
//	GET /cm/live/{channelId}/ranges?quality&audio&from&to&useUnjudged&minPrograms
//	                                                     ライブで見た区間の CM の区間（集めた CM の指紋で見つける。時刻は Unix ミリ秒）
//	GET /cm/live/{channelId}/events?quality&audio&span&useUnjudged&minPrograms
//	                                                     直近 span ミリ秒の CM の区間を SSE で送り、変わるたびに送り直す
func NewCMHandler(rec CMRecorded, live CMLive) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /cm/recorded/{videoFileId}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("videoFileId"), 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "videoFileId が正しくありません")
			return
		}
		// channelId は局のウォーターマークの型を選ぶのに使う（なければ解析したときのチャンネル）
		channelID, _ := strconv.ParseInt(r.URL.Query().Get("channelId"), 10, 64)
		state, signals, msg := rec.Peek(id, max(channelID, 0))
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
	// 再生バーに CM の区間を出すのと、サムネイルを選ぶときに CM の場面を外すのに使う。まだ解析していなければ state だけ返す
	mux.HandleFunc("GET /cm/recorded/{videoFileId}/ranges", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		id, err := strconv.ParseInt(r.PathValue("videoFileId"), 10, 64)
		duration, derr := strconv.ParseFloat(q.Get("duration"), 64)
		if err != nil || id <= 0 || (q.Has("duration") && (derr != nil || duration <= 0)) {
			writeError(w, http.StatusBadRequest, "videoFileId と duration が正しくありません")
			return
		}
		// channelId は局のウォーターマークの型を選ぶのに使う（なければ解析したときのチャンネル）
		channelID, _ := strconv.ParseInt(q.Get("channelId"), 10, 64)
		state, signals, msg := rec.Peek(id, max(channelID, 0))
		w.Header().Set("Cache-Control", "no-store")
		if state == cmsignal.Failed {
			writeJSON(w, http.StatusOK, map[string]any{"state": state, "error": msg})
			return
		}
		if state != cmsignal.Ready || !q.Has("duration") {
			writeJSON(w, http.StatusOK, map[string]any{"state": state})
			return
		}
		ranges := [][2]float64{}
		for _, s := range cmsignal.RecordedCM(signals, duration, q.Get("lateStart") == "true") {
			ranges = append(ranges, [2]float64{s.From, s.To})
		}
		writeJSON(w, http.StatusOK, map[string]any{"state": state, "ranges": ranges})
	})
	mux.HandleFunc("GET /cm/live/{channelId}/ranges", func(w http.ResponseWriter, r *http.Request) {
		key, filter, ok := liveCMQuery(w, r)
		if !ok {
			return
		}
		q := r.URL.Query()
		from, ferr := strconv.ParseInt(q.Get("from"), 10, 64)
		to, terr := strconv.ParseInt(q.Get("to"), 10, 64)
		if ferr != nil || terr != nil || to <= from || time.Duration(to-from)*time.Millisecond > cmLiveMaxSpan {
			writeError(w, http.StatusBadRequest, "時間の指定が正しくありません")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, live.Get(key, time.UnixMilli(from), time.UnixMilli(to), filter))
	})
	mux.HandleFunc("GET /cm/live/{channelId}/events", func(w http.ResponseWriter, r *http.Request) {
		key, filter, ok := liveCMQuery(w, r)
		if !ok {
			return
		}
		span, err := strconv.ParseInt(r.URL.Query().Get("span"), 10, 64)
		if err != nil || span <= 0 || time.Duration(span)*time.Millisecond > cmLiveMaxSpan {
			writeError(w, http.StatusBadRequest, "時間の指定が正しくありません")
			return
		}
		serveLiveCMEvents(w, r, live, key, time.Duration(span)*time.Millisecond, filter)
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

// liveCMQuery はライブの CM を聞くクエリ（チャンネル・画質・音声と CM の設定）。正しくなければ 400 を返して false
func liveCMQuery(w http.ResponseWriter, r *http.Request) (string, cmlibrary.LiveFilter, bool) {
	q := r.URL.Query()
	id, err := strconv.ParseInt(r.PathValue("channelId"), 10, 64)
	src := media.Source{Kind: media.Live, ChannelID: id, Audio: media.Audio(q.Get("audio"))}
	if err != nil || src.Validate() != nil || q.Get("quality") == "" {
		writeError(w, http.StatusBadRequest, "チャンネル・画質・音声の指定が正しくありません")
		return "", cmlibrary.LiveFilter{}, false
	}
	minPrograms, err := strconv.Atoi(q.Get("minPrograms"))
	if err != nil || minPrograms < 1 {
		writeError(w, http.StatusBadRequest, "minPrograms が正しくありません")
		return "", cmlibrary.LiveFilter{}, false
	}
	key, _ := src.ShareKey(q.Get("quality"))
	return key, cmlibrary.LiveFilter{UseUnjudged: q.Get("useUnjudged") == "true", MinPrograms: minPrograms}, true
}

const (
	// cmLiveEventsInterval は、変わったと知らされなくても区間を作り直す間隔。
	// 作り直すときに、新しいセグメントの音の指紋を頼む（頼まないと、音で見つける CM が見つからない）
	cmLiveEventsInterval = time.Second
	// cmLiveKeepAlive は、区間が変わらなくても送り直す間隔（つながっているかを確かめる）
	cmLiveKeepAlive = 15 * time.Second
)

// liveCMEvent は SSE で送る CM の区間（LiveCM のうち、画面が使うところ）
type liveCMEvent struct {
	Ranges  [][2]int64 `json:"ranges"`
	Pending bool       `json:"pending"`
}

// serveLiveCMEvents は直近 span の CM の区間を SSE で送る。区間が変わったと知らされるか、cmLiveEventsInterval ごとに作り直し、
// 変わっていれば送る。画面が 1 秒ごとに聞き直すより早く、見つけたらすぐ届く
func serveLiveCMEvents(w http.ResponseWriter, r *http.Request, live CMLive, key string, span time.Duration, filter cmlibrary.LiveFilter) {
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	tick := time.NewTicker(cmLiveEventsInterval)
	defer tick.Stop()
	var last []byte
	var sentAt time.Time
	for {
		changed := live.Changed()
		now := time.Now()
		got := live.Get(key, now.Add(-span), now, filter)
		b, err := json.Marshal(liveCMEvent{Ranges: got.Ranges, Pending: got.Pending})
		if err != nil {
			return
		}
		if !bytes.Equal(b, last) || now.Sub(sentAt) >= cmLiveKeepAlive {
			if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil || rc.Flush() != nil {
				return
			}
			last, sentAt = b, now
		}
		select {
		case <-r.Context().Done():
			return
		case <-changed:
		case <-tick.C:
		}
	}
}
