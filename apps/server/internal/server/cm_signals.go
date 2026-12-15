package server

import (
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
)

// CM を見分けるための手がかり。録画は transcoder が無音・シーンチェンジ・局ロゴを取り出し、画面が見分け方 E で CM の区間を決める。
// ライブは transcoder が集めた CM の音と映像の指紋で CM の区間を見つける。ここでチャンネルを確かめてから
// transcoder の /cm/ に転送する

// cmSignalsMaxBytes は transcoder の返事の上限（3 時間分の無音とシーンチェンジでも数百 KB）
const cmSignalsMaxBytes = 8 << 20

// recordedCMSignals は録画の videoFileId のファイルの手がかり
func (srv *Server) recordedCMSignals(w http.ResponseWriter, r *http.Request) {
	id, ok := recordedID(w, r)
	if !ok {
		return
	}
	videoFileID, err := strconv.ParseInt(r.URL.Query().Get("videoFileId"), 10, 64)
	if err != nil || videoFileID <= 0 {
		writeError(w, http.StatusBadRequest, "videoFileId を指定してください")
		return
	}
	if srv.store.IsTrashed(id) {
		writeError(w, http.StatusNotFound, "録画はゴミ箱にあります")
		return
	}
	// 録画のファイルでなければ断る（ほかの録画のファイルを解析させない）
	var rec struct {
		ChannelID  int64  `json:"channelId"`
		Name       string `json:"name"`
		VideoFiles []struct {
			ID int64 `json:"id"`
		} `json:"videoFiles"`
	}
	// EPGStation は isHalfWidth がないと 400 を返す
	u := srv.cfg.EPGStationURL.JoinPath(recordedAPIPath(id))
	u.RawQuery = "isHalfWidth=true"
	if err := srv.getJSON(r.Context(), u, &rec); isNotFound(err) {
		writeError(w, http.StatusNotFound, "録画がありません")
		return
	} else if err != nil {
		writeError(w, http.StatusBadGateway, "EPGStation に接続できません")
		return
	}
	if !slices.ContainsFunc(rec.VideoFiles, func(f struct {
		ID int64 `json:"id"`
	}) bool {
		return f.ID == videoFileID
	}) {
		writeError(w, http.StatusBadRequest, "録画のファイルの指定が正しくありません")
		return
	}
	if !srv.allowCMChannel(w, r, rec.ChannelID) {
		return
	}
	// 局のウォーターマークの型を選ぶため、録画のチャンネルも渡す。
	// 番組名は、型のない局で型を覚えるのに使う（同じ番組の録画を 1 本と数える）
	u = srv.cfg.TranscoderURL.JoinPath("/cm/recorded", strconv.FormatInt(videoFileID, 10))
	u.RawQuery = url.Values{"channelId": {strconv.FormatInt(rec.ChannelID, 10)}, "title": {rec.Name}}.Encode()
	srv.forwardCMSignals(w, r, u)
}

// liveCM はライブで見た区間の CM の区間（集めた CM の指紋で見つける）。クエリ（quality・audio・from・to）は transcoder が確かめる。
// どの集めた CM を使うかは CM の設定で決める（クライアントからは受け取らない）
func (srv *Server) liveCM(w http.ResponseWriter, r *http.Request) {
	channelID, err := strconv.ParseInt(r.PathValue("channelId"), 10, 64)
	if err != nil || channelID <= 0 {
		writeError(w, http.StatusBadRequest, "チャンネルの指定が正しくありません")
		return
	}
	if !srv.allowCMChannel(w, r, channelID) {
		return
	}
	q := r.URL.Query()
	settings := srv.store.CMSettings()
	u := srv.cfg.TranscoderURL.JoinPath("/cm/live", strconv.FormatInt(channelID, 10), "ranges")
	u.RawQuery = url.Values{"quality": {q.Get("quality")}, "audio": {q.Get("audio")}, "from": {q.Get("from")}, "to": {q.Get("to")},
		"useUnjudged": {strconv.FormatBool(settings.UseUnjudged)}, "minPrograms": {strconv.Itoa(settings.MinPrograms)}}.Encode()
	srv.forwardCMSignals(w, r, u)
}

// liveCMEvents は liveCM の区間を SSE で受け取り続ける（transcoder が見つけたらすぐ送る）。
// span は直近何ミリ秒の区間か（クエリは transcoder が確かめる）
func (srv *Server) liveCMEvents(w http.ResponseWriter, r *http.Request) {
	channelID, err := strconv.ParseInt(r.PathValue("channelId"), 10, 64)
	if err != nil || channelID <= 0 {
		writeError(w, http.StatusBadRequest, "チャンネルの指定が正しくありません")
		return
	}
	if !srv.allowCMChannel(w, r, channelID) {
		return
	}
	q := r.URL.Query()
	settings := srv.store.CMSettings()
	u := srv.cfg.TranscoderURL.JoinPath("/cm/live", strconv.FormatInt(channelID, 10), "events")
	u.RawQuery = url.Values{"quality": {q.Get("quality")}, "audio": {q.Get("audio")}, "span": {q.Get("span")},
		"useUnjudged": {strconv.FormatBool(settings.UseUnjudged)}, "minPrograms": {strconv.Itoa(settings.MinPrograms)}}.Encode()
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u.String(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// 見ている間つなぎ続けるので、時間の上限のない client で受ける
	res, err := (&http.Client{}).Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "transcoder に接続できません")
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(res.StatusCode)
		_, _ = io.Copy(w, io.LimitReader(res.Body, cmSignalsMaxBytes))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	// 届いた分をすぐ送る（溜めると、見つけた CM が画面に届くのが遅れる）
	rc := http.NewResponseController(w)
	buf := make([]byte, 32<<10)
	for {
		n, err := res.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil || rc.Flush() != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// allowCMChannel は CM の流れないチャンネル（NHK）なら 404 を返して false（解析させない）
func (srv *Server) allowCMChannel(w http.ResponseWriter, r *http.Request, channelID int64) bool {
	noCM, err := srv.noCMChannels(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "EPGStation に接続できません")
		return false
	}
	if noCM[channelID] {
		writeError(w, http.StatusNotFound, "CM の流れないチャンネルです")
		return false
	}
	return true
}

// forwardCMSignals は transcoder の返事をそのまま返す
func (srv *Server) forwardCMSignals(w http.ResponseWriter, r *http.Request, u *url.URL) {
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u.String(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	res, err := srv.client.Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "transcoder に接続できません")
		return
	}
	defer res.Body.Close()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(res.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(res.Body, cmSignalsMaxBytes))
}
