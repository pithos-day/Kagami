package server

import "net/http"

// experimental は試験的な機能をアプリ全体で有効にしているか。
// 一般ユーザーも、表示の設定を選べるかどうかを決めるために読む
func (srv *Server) experimental(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": srv.store.Experimental()})
}

// updateExperimental は試験的な機能を有効にするかを変える（管理者だけ）
func (srv *Server) updateExperimental(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Enabled == nil {
		writeError(w, http.StatusBadRequest, "enabled を指定してください")
		return
	}
	if err := srv.store.SetExperimental(*body.Enabled); err != nil {
		writeStoreError(w, err)
		return
	}
	srv.experimental(w, r)
}
