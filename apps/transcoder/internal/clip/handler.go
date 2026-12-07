package clip

import (
	"encoding/json"
	"errors"
	"net/http"
)

// Handler は server から呼ぶ API。proxy は /api/* しか通さないので、外からは呼べない
//
//	POST   /clips/{id}          クリップを作る（Request）。できるまで待って Result を返す
//	GET    /clips/{id}/{file}   できた clip.mp4 か thumb.jpg
//	DELETE /clips/{id}          作業場所を消す
func (m *Manager) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /clips/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req Request
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "リクエストの形が正しくありません"})
			return
		}
		result, err := m.Make(r.Context(), r.PathValue("id"), req)
		switch {
		case err == nil:
			writeJSON(w, http.StatusOK, result)
		case errors.Is(err, ErrGap) || errors.Is(err, ErrNotCovered):
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		case req.Validate() != nil:
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		default:
			m.logger.Warn("クリップを作れませんでした", "id", r.PathValue("id"), "err", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		}
	})
	mux.HandleFunc("GET /clips/{id}/{file}", func(w http.ResponseWriter, r *http.Request) {
		path, ok := m.File(r.PathValue("id"), r.PathValue("file"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, path)
	})
	mux.HandleFunc("DELETE /clips/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := m.Delete(r.PathValue("id")); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
