package server

import (
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"
)

// CM の区間。録画は transcoder が無音・局ロゴ・局のウォーターマークを取り出して CM の区間を決め、
// ライブは transcoder が集めた CM の音と映像の指紋で CM の区間を見つける。ここでチャンネルを確かめてから
// transcoder の /cm/ に転送する

// cmSignalsMaxBytes は transcoder の返事の上限（3 時間分の区間でも数十 KB）
const cmSignalsMaxBytes = 8 << 20

// recordedCM は録画の videoFileId のファイルの CM の区間（ファイルの先頭からの秒数）。
// まだ検出していなければ state だけ返す（CM を集めるときに検出する。録画を開いただけでは検出しない）
func (srv *Server) recordedCM(w http.ResponseWriter, r *http.Request) {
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
	// 録画のファイルでなければ断る（ほかの録画のファイルの区間を読ませない）
	var rec sceneRecorded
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
	if !slices.ContainsFunc(rec.VideoFiles, func(f cmVideoFile) bool { return f.ID == videoFileID }) {
		writeError(w, http.StatusBadRequest, "録画のファイルの指定が正しくありません")
		return
	}
	if !srv.allowCMChannel(w, r, rec.ChannelID) {
		return
	}
	// 局のウォーターマークの型を選ぶため、録画のチャンネルも渡す
	u = srv.cfg.TranscoderURL.JoinPath("/cm/recorded", strconv.FormatInt(videoFileID, 10), "ranges")
	query := url.Values{"channelId": {strconv.FormatInt(rec.ChannelID, 10)}}
	u.RawQuery = query.Encode()
	// まだ検出していなければ、録画の長さは調べない（検出を待つ間、画面は何度も聞き直す）
	var res struct {
		State string `json:"state"`
		Error string `json:"error,omitempty"`
	}
	if err := srv.getJSON(r.Context(), u, &res); err != nil || res.State == "" {
		writeError(w, http.StatusBadGateway, "transcoder に接続できません")
		return
	}
	if res.State != "ready" {
		// 聞き直さずに、いまの返事を返す（聞き直す間に検出が終わると、区間のない ready が返る）
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, res)
		return
	}
	// 区間は、ファイルの長さと、番組の途中から録れた録画かで決まる（サムネイルを選ぶときと同じ求め方）
	var d struct {
		Duration float64 `json:"duration"`
	}
	if err := srv.getJSON(r.Context(), srv.cfg.EPGStationURL.JoinPath("/api/videos", strconv.FormatInt(videoFileID, 10), "duration"), &d); err != nil || d.Duration <= 0 {
		writeError(w, http.StatusBadGateway, "録画の長さを取得できません")
		return
	}
	// 録画中なら、いま測った長さで見積もる
	var recordingAt int64
	if rec.IsRecording {
		recordingAt = time.Now().UnixMilli()
	}
	fileStart := srv.fileStartAt(id, videoFileID, rec.StartAt, rec.EndAt, d.Duration, recordingAt)
	query.Set("duration", strconv.FormatFloat(d.Duration, 'f', -1, 64))
	query.Set("lateStart", strconv.FormatBool(startedLate(rec.StartAt, fileStart)))
	u.RawQuery = query.Encode()
	srv.forwardCMSignals(w, r, u)
}

// cmChannelID は、パスのチャンネル（channelId）が CM を見分けてよいチャンネルなら、その ID。そうでなければ断る
func (srv *Server) cmChannelID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	channelID, err := strconv.ParseInt(r.PathValue("channelId"), 10, 64)
	if err != nil || channelID <= 0 {
		writeError(w, http.StatusBadRequest, "チャンネルの指定が正しくありません")
		return 0, false
	}
	return channelID, srv.allowCMChannel(w, r, channelID)
}

// liveCM はライブで見た区間の CM の区間（集めた CM の指紋で見つける）。クエリ（quality・audio・from・to）は transcoder が確かめる。
// どの集めた CM を使うかは CM の設定で決める（クライアントからは受け取らない）
func (srv *Server) liveCM(w http.ResponseWriter, r *http.Request) {
	channelID, ok := srv.cmChannelID(w, r)
	if !ok {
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
	channelID, ok := srv.cmChannelID(w, r)
	if !ok {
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
