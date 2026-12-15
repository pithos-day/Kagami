package server

import (
	"net/http"
	"time"
)

// clock は server の時計（Unix ミリ秒）。端末は往復の時間と合わせて自分の時計とのずれを求める。
// TV は再生位置をこの時計の時刻と一緒に知らせ、手元の画面はそれを見て TV と同じ場面を流す
func (srv *Server) clock(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]int64{"now": time.Now().UnixMilli()})
}
