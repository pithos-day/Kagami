package server

import (
	"errors"
	"net/http"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// preferences はログイン中のユーザーの表示の設定（保存した項目だけ）
func (srv *Server) preferences(w http.ResponseWriter, r *http.Request) {
	prefs := srv.store.Preferences(userFrom(r.Context()).ID)
	if prefs == nil {
		prefs = map[string]string{}
	}
	writeJSON(w, http.StatusOK, prefs)
}

// putPreference は表示の設定を 1 項目だけ保存する（別の端末で変えたほかの項目を上書きしない）
func (srv *Server) putPreference(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Value string `json:"value"`
	}
	// ショートカットはすべての操作のキーを変えると長くなる（値の上限は store の preferenceMaxLen。JSON の文字列にすると引用符の分だけ伸びる）
	if !readJSONLimit(w, r, &body, 32<<10) {
		return
	}
	err := srv.store.SetPreference(userFrom(r.Context()).ID, r.PathValue("key"), body.Value)
	switch {
	case errors.Is(err, store.ErrInvalidPreference):
		writeError(w, http.StatusBadRequest, err.Error())
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error())
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
