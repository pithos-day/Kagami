package cmlibrary

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
)

// Handler は server から呼ぶ API。proxy は /api/* しか通さないので、外からは呼べない（server は管理者だけに通す）
//
//	POST /cm/library/harvest                 録画 1 本から CM を集める（Request）。終わるまで待って Harvested を返す
//	GET  /cm/library/harvested               集め終えた録画（recordedId ごとの Harvested）
//	GET  /cm/library/live                    巻き戻し用のセグメントが残っている区間（チャンネルごと）と、集め終えた番組（programId ごと）
//	POST /cm/library/harvest-live            ライブで見た番組 1 本から CM を集める（LiveRequest）。終わるまで待って Harvested を返す
//	GET  /cm/library/entries                 集めた CM
//	GET  /cm/library/entries/{id}/{file}     CM の clip.mp4 か thumb.jpg
//	PUT  /cm/library/entries/{id}/verdict    人の判定（{"verdict": "cm" | "notCm" | ""}）
func Handler(lib *Library, harvester *Harvester) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /cm/library/harvest", func(w http.ResponseWriter, r *http.Request) {
		var req Request
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "リクエストの形が正しくありません")
			return
		}
		result, err := harvester.Harvest(r.Context(), req)
		switch {
		case err == nil:
			writeResponse(w, http.StatusOK, result)
		case errors.Is(err, ErrRecording):
			writeError(w, http.StatusConflict, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
	})
	mux.HandleFunc("GET /cm/library/live", func(w http.ResponseWriter, _ *http.Request) {
		programs := map[string]Harvested{}
		for id, h := range lib.HarvestedPrograms() {
			programs[strconv.FormatInt(id, 10)] = h
		}
		writeResponse(w, http.StatusOK, map[string]any{"coverage": harvester.Coverage(), "programs": programs})
	})
	mux.HandleFunc("POST /cm/library/harvest-live", func(w http.ResponseWriter, r *http.Request) {
		var req LiveRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "リクエストの形が正しくありません")
			return
		}
		result, err := harvester.HarvestLive(r.Context(), req)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeResponse(w, http.StatusOK, result)
	})
	mux.HandleFunc("GET /cm/library/harvested", func(w http.ResponseWriter, _ *http.Request) {
		out := map[string]Harvested{}
		for id, h := range lib.HarvestedRecords() {
			out[strconv.FormatInt(id, 10)] = h
		}
		writeResponse(w, http.StatusOK, map[string]any{"records": out})
	})
	mux.HandleFunc("GET /cm/library/entries", func(w http.ResponseWriter, _ *http.Request) {
		writeResponse(w, http.StatusOK, map[string]any{"entries": lib.Entries()})
	})
	mux.HandleFunc("GET /cm/library/entries/{id}/{file}", func(w http.ResponseWriter, r *http.Request) {
		path, ok := lib.File(r.PathValue("id"), r.PathValue("file"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, path)
	})
	mux.HandleFunc("PUT /cm/library/entries/{id}/verdict", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Verdict Verdict `json:"verdict"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "リクエストの形が正しくありません")
			return
		}
		e, err := lib.Judge(r.PathValue("id"), body.Verdict)
		switch {
		case err == nil:
			writeResponse(w, http.StatusOK, e)
		case errors.Is(err, ErrNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case !body.Verdict.valid():
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
	})
	return mux
}

func writeResponse(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeResponse(w, status, map[string]string{"error": msg})
}
