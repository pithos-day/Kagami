package archive

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
)

// Handler は server から呼ぶ API。proxy は /api/* しか通さないので、外からは呼べない
//
//	POST   /archive/jobs                 エンコードを始める（Request）。動いているジョブがあれば 409
//	GET    /archive/jobs/current         今のジョブの状態（Status）。なければ 404
//	GET    /archive/jobs/{id}/{file}     終わったジョブの captions.json か sub.m4a
//	DELETE /archive/jobs/{id}            ジョブを止めて作業用のファイルを消す
func (m *Manager) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /archive/jobs", func(w http.ResponseWriter, r *http.Request) {
		var req Request
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "リクエストの形が正しくありません"})
			return
		}
		if err := m.Start(req); err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, ErrBusy) {
				status = http.StatusConflict
			}
			writeJSON(w, status, map[string]string{"error": err.Error()})
			return
		}
		status, _ := m.Current()
		writeJSON(w, http.StatusAccepted, status)
	})
	mux.HandleFunc("GET /archive/jobs/current", func(w http.ResponseWriter, _ *http.Request) {
		status, ok := m.Current()
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "ジョブがありません"})
			return
		}
		writeJSON(w, http.StatusOK, status)
	})
	mux.HandleFunc("GET /archive/jobs/{id}/{file}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		path, ok := m.File(id, r.PathValue("file"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, path)
	})
	mux.HandleFunc("DELETE /archive/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || !m.Delete(id) {
			http.NotFound(w, r)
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
