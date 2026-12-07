package archive

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
)

// Handler は server から呼ぶ API。proxy は /api/* しか通さないので、外からは呼べない
//
//	POST   /archive/jobs                 エンコードを始める（Request）。同じ録画のジョブがあれば 409
//	GET    /archive/jobs                 全部のジョブの状態（[]Status）
//	GET    /archive/jobs/{id}/{file}     終わったジョブの captions.json か sub.m4a
//	DELETE /archive/jobs/{id}            ジョブを止めて作業用のファイルを消す
//	GET    /archive/raw                  視聴したときに受信した TS の残っている区間（RawCoverage）。残していなければ 404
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
			if errors.Is(err, ErrBusy) || errors.Is(err, ErrGaps) || errors.Is(err, ErrNotCovered) {
				status = http.StatusConflict
			}
			writeJSON(w, status, map[string]string{"error": err.Error()})
			return
		}
		status, _ := m.Status(req.RecordedID)
		writeJSON(w, http.StatusAccepted, status)
	})
	mux.HandleFunc("GET /archive/jobs", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, m.List())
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
	mux.HandleFunc("GET /archive/raw", func(w http.ResponseWriter, r *http.Request) {
		cov, ok := m.RawCoverage()
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, http.StatusOK, cov)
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
