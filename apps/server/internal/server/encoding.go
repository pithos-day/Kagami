package server

import (
	"errors"
	"net/http"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// activeEncoding は transcoder がいま使っているエンコード設定（transcoder の GET /encoding）
type activeEncoding struct {
	Settings store.Encoding `json:"settings"`
	// server から読めずに既定の値で動いているとき、その理由
	Error string   `json:"error,omitempty"`
	Fixed []string `json:"fixed,omitempty"`
	// GPU を使えるか（vaapi / software）
	HWAccel string `json:"hwaccel"`
	// GPU を選んだのに使えず、CPU で変換しているものの説明
	Notes []string `json:"notes,omitempty"`
}

// internalEncoding は transcoder が起動したときに読むエンコード設定。
// ログインを確かめないので、proxy が転送しない /internal/ に置く（compose のネットワークの中からだけ届く）
func (srv *Server) internalEncoding(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, srv.store.Encoding())
}

// encoding は保存した設定と、transcoder が使っている設定（届かなければ null）。
// 2 つが違えば、transcoder を再起動するまで反映されていない
func (srv *Server) encoding(w http.ResponseWriter, r *http.Request) {
	body := map[string]any{
		"saved":    srv.store.Encoding(),
		"defaults": store.DefaultEncoding(),
		"active":   nil,
	}
	var active activeEncoding
	if err := srv.getJSON(r.Context(), srv.cfg.TranscoderURL.JoinPath("/encoding"), &active); err != nil {
		body["activeError"] = "transcoder に接続できないので、いま使っている設定が分かりません"
	} else {
		body["active"] = active
	}
	writeJSON(w, http.StatusOK, body)
}

func (srv *Server) updateEncoding(w http.ResponseWriter, r *http.Request) {
	var e store.Encoding
	if !readJSON(w, r, &e) {
		return
	}
	if err := srv.store.SetEncoding(e); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, store.ErrInvalidEncoding) {
			status = http.StatusBadRequest
		}
		writeError(w, status, err.Error())
		return
	}
	srv.encoding(w, r)
}
