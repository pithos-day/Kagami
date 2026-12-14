package server

import (
	"net/http"
	"time"
)

// clock は server の時計（Unix ミリ秒）。端末は往復の時間と合わせて自分の時計とのずれを求め、
// どの端末でもライブの同じ場面を同じ時刻に流す（ライブのセグメントの放送時刻は、同じ機械の transcoder の時計で付く）
func (srv *Server) clock(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]int64{"now": time.Now().UnixMilli()})
}
