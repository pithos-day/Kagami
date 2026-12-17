package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

const (
	// ゴミ箱に入れた録画を残す期間。過ぎたら EPGStation から消す
	trashRetention = 7 * 24 * time.Hour
	trashInterval  = 10 * time.Minute
)

// trashRecordedInfo はゴミ箱に入れるときに EPGStation から読む録画の情報
type trashRecordedInfo struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	ChannelID   int64   `json:"channelId"`
	StartAt     int64   `json:"startAt"`
	EndAt       int64   `json:"endAt"`
	IsRecording bool    `json:"isRecording"`
	IsProtected bool    `json:"isProtected"`
	Thumbnails  []int64 `json:"thumbnails"`
	VideoFiles  []struct {
		ID   int64 `json:"id"`
		Size int64 `json:"size"`
	} `json:"videoFiles"`
}

// videoFileIDs は録画のファイルの ID
func (rec trashRecordedInfo) videoFileIDs() []int64 {
	ids := make([]int64, 0, len(rec.VideoFiles))
	for _, f := range rec.VideoFiles {
		ids = append(ids, f.ID)
	}
	return ids
}

// videoPathID は EPGStation の /api/videos/{id} と /api/videos/{id}/duration からファイルの ID を取り出す
func videoPathID(p string) (int64, bool) {
	rest, ok := strings.CutPrefix(p, "/api/videos/")
	if !ok {
		return 0, false
	}
	rest = strings.TrimSuffix(rest, "/duration")
	id, err := strconv.ParseInt(rest, 10, 64)
	return id, err == nil && id > 0
}

// previewPathID は transcoder の /api/play/preview/recorded/{videoFileId}（と、その下）からファイルの ID を取り出す
func previewPathID(p string) (int64, bool) {
	rest, ok := strings.CutPrefix(p, "/api/play/preview/recorded/")
	if !ok {
		return 0, false
	}
	rest, _, _ = strings.Cut(rest, "/")
	id, err := strconv.ParseInt(rest, 10, 64)
	return id, err == nil && id > 0
}

// withoutTrashedPreview は、ゴミ箱の録画のプレビューを消えたものとして断ってから next に渡す
func (srv *Server) withoutTrashedPreview(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id, ok := previewPathID(r.URL.Path); ok && srv.store.IsTrashedVideoFile(id) {
			writeError(w, http.StatusNotFound, "録画はゴミ箱にあります")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (srv *Server) fetchTrashRecorded(ctx context.Context, id int64) (trashRecordedInfo, error) {
	u := srv.cfg.EPGStationURL.JoinPath(recordedAPIPath(id))
	u.RawQuery = "isHalfWidth=true"
	var rec trashRecordedInfo
	err := srv.getJSON(ctx, u, &rec)
	if isNotFound(err) {
		return rec, errRecordedNotFound
	}
	return rec, err
}

// recordedAPIPath は EPGStation の録画の API のパス（/api/recorded/{id}）
func recordedAPIPath(id int64) string {
	return "/api/recorded/" + strconv.FormatInt(id, 10)
}

// recordedPathID は EPGStation の /api/recorded/{id} から録画 ID を取り出す（recordedAPIPath の逆）
func recordedPathID(p string) (int64, bool) {
	rest, ok := strings.CutPrefix(p, "/api/recorded/")
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	return id, err == nil && id > 0
}

// trashRecorded は録画をすぐには消さずにゴミ箱に入れる。EPGStation では保護して、自動削除でも消えないようにする。
// Kagami からの録画の削除（DELETE /api/epg/recorded/{id}）はすべてここに来る
func (srv *Server) trashRecorded(w http.ResponseWriter, r *http.Request, id int64) {
	if srv.store.IsTrashed(id) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	ctx := r.Context()
	rec, err := srv.fetchTrashRecorded(ctx, id)
	switch {
	case errors.Is(err, errRecordedNotFound):
		writeError(w, http.StatusNotFound, "録画がありません")
		return
	case err != nil:
		writeError(w, http.StatusBadGateway, "EPGStation に接続できません")
		return
	case rec.IsRecording:
		writeError(w, http.StatusConflict, "録画中の番組は削除できません")
		return
	case rec.IsProtected:
		// 保護した録画をゴミ箱に入れると、元に戻したときに保護が外れてしまう
		writeError(w, http.StatusConflict, "保護を外すと削除できます")
		return
	}
	path := recordedAPIPath(id)
	if err := srv.epgDo(ctx, http.MethodPut, path+"/protect"); err != nil {
		srv.cfg.Logger.Warn("ゴミ箱に入れる録画を保護できません", "recordedId", id, "err", err)
		writeError(w, http.StatusBadGateway, "録画を保護できないので、ゴミ箱に入れられません")
		return
	}
	t := store.Trashed{
		TrashedAt: time.Now().UnixMilli(), By: userFrom(ctx).ID,
		Name: rec.Name, ChannelID: rec.ChannelID, StartAt: rec.StartAt, EndAt: rec.EndAt,
	}
	for _, f := range rec.VideoFiles {
		t.Size += f.Size
	}
	t.VideoFiles = rec.videoFileIDs()
	if len(rec.Thumbnails) > 0 {
		t.Thumbnail = rec.Thumbnails[0]
	}
	if err := srv.store.TrashRecorded(id, t); err != nil {
		_ = srv.epgDo(context.WithoutCancel(ctx), http.MethodPut, path+"/unprotect")
		srv.cfg.Logger.Error("ゴミ箱に入れた記録を保存できません", "recordedId", id, "err", err)
		writeError(w, http.StatusInternalServerError, "ゴミ箱に入れられません")
		return
	}
	srv.cfg.Logger.Info("録画をゴミ箱に入れました", "recordedId", id, "name", rec.Name)
	w.WriteHeader(http.StatusNoContent)
}

type trashItem struct {
	ID int64 `json:"id"`
	store.Trashed
	// 自動で消す時刻（Unix ミリ秒）
	PurgeAt int64 `json:"purgeAt"`
}

// listTrash はゴミ箱の録画とクリップを、入れた新しい順に返す。
// 録画は管理者だけに返し、クリップは自分が作ったものだけ（管理者は全部）を返す
func (srv *Server) listTrash(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	items := []trashItem{}
	if u.Role == store.Admin {
		for id, t := range srv.store.Trash() {
			items = append(items, trashItem{ID: id, Trashed: t, PurgeAt: t.TrashedAt + trashRetention.Milliseconds()})
		}
	}
	slices.SortFunc(items, func(a, b trashItem) int {
		return cmp.Or(cmp.Compare(b.TrashedAt, a.TrashedAt), cmp.Compare(b.ID, a.ID))
	})
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "clips": srv.trashedClips(u), "retentionMs": trashRetention.Milliseconds()})
}

// restoreTrash は録画をゴミ箱から出し、保護を外す
func (srv *Server) restoreTrash(w http.ResponseWriter, r *http.Request) {
	id, ok := recordedID(w, r)
	if !ok {
		return
	}
	if !srv.store.IsTrashed(id) {
		writeError(w, http.StatusNotFound, "ゴミ箱にない録画です")
		return
	}
	path := recordedAPIPath(id)
	if _, err := srv.fetchTrashRecorded(r.Context(), id); errors.Is(err, errRecordedNotFound) {
		srv.forgetRecorded(id)
		writeError(w, http.StatusNotFound, "録画はもうありません")
		return
	}
	if err := srv.epgDo(r.Context(), http.MethodPut, path+"/unprotect"); err != nil {
		srv.cfg.Logger.Warn("ゴミ箱から出す録画の保護を外せません", "recordedId", id, "err", err)
		writeError(w, http.StatusBadGateway, "録画の保護を外せないので、元に戻せません")
		return
	}
	if err := srv.store.RestoreRecorded(id); err != nil {
		writeError(w, http.StatusInternalServerError, "元に戻せません")
		return
	}
	srv.cfg.Logger.Info("録画をゴミ箱から戻しました", "recordedId", id)
	w.WriteHeader(http.StatusNoContent)
}

// purgeTrashHandler はゴミ箱の録画を今すぐ消す
func (srv *Server) purgeTrashHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := recordedID(w, r)
	if !ok {
		return
	}
	t, ok := srv.store.TrashedRecorded(id)
	if !ok {
		writeError(w, http.StatusNotFound, "ゴミ箱にない録画です")
		return
	}
	if _, err := srv.purgeTrashed(r.Context(), id, t); err != nil {
		srv.cfg.Logger.Warn("ゴミ箱の録画を消せません", "recordedId", id, "err", err)
		writeError(w, http.StatusBadGateway, "録画を消せません")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// purgeTrashed はゴミ箱の録画を EPGStation から消し、Kagami の記録も消す。
// 録画がもうないときや、入れたときと別の録画になっているときは、記録だけ消して録画には触らない。
// 録画がどうなったかを返す（err が nil でも、消したとは限らない）
func (srv *Server) purgeTrashed(ctx context.Context, id int64, t store.Trashed) (purgeOutcome, error) {
	rec, err := srv.fetchTrashRecorded(ctx, id)
	if errors.Is(err, errRecordedNotFound) {
		srv.forgetRecorded(id)
		return purgeGone, nil
	}
	if err != nil {
		return purgeKept, err
	}
	if rec.StartAt != t.StartAt {
		srv.cfg.Logger.Warn("ゴミ箱に入れたときと別の録画なので消しません", "recordedId", id, "name", rec.Name)
		return purgeKept, srv.store.RestoreRecorded(id)
	}
	if rec.IsRecording {
		return purgeKept, fmt.Errorf("録画 %d は録画中です", id)
	}
	path := recordedAPIPath(id)
	if rec.IsProtected {
		if err := srv.epgDo(ctx, http.MethodPut, path+"/unprotect"); err != nil {
			return purgeKept, fmt.Errorf("保護を外せません: %w", err)
		}
	}
	if err := srv.epgDo(ctx, http.MethodDelete, path); err != nil {
		return purgeKept, err
	}
	srv.forgetRecorded(id)
	srv.forgetUsage()
	srv.cfg.Logger.Info("ゴミ箱の録画を消しました", "recordedId", id, "name", rec.Name)
	return purgeRemoved, nil
}

// purgeOutcome は purgeTrashed のあと、録画がどうなったか
type purgeOutcome int

const (
	// purgeKept は録画が残っている（別の録画だった、消せなかった）
	purgeKept purgeOutcome = iota
	// purgeRemoved は録画を消した
	purgeRemoved
	// purgeGone は録画がすでになかった
	purgeGone
)

// KeepTrash は ctx が終わるまで、ゴミ箱に入れてから期限が過ぎた録画を消す
func KeepTrash(ctx context.Context, cfg Config, s *store.Store) {
	srv := &Server{cfg: cfg, store: s, client: &http.Client{Timeout: 30 * time.Second}}
	runEvery(ctx, cfg.Logger, trashInterval, func(warn func(string, error)) {
		warn("ゴミ箱の録画を消せません", srv.purgeExpiredTrash(ctx, time.Now()))
		warn("ゴミ箱の録画のファイルを確かめられません", srv.refreshTrashedVideoFiles(ctx))
		warn("ゴミ箱のクリップを消せません", srv.purgeExpiredClips(time.Now()))
	})
}

func (srv *Server) purgeExpiredTrash(ctx context.Context, now time.Time) error {
	var errs []error
	for id, t := range srv.store.Trash() {
		// 入れた時刻が分からない記録は消さない（壊れた記録で録画を消さないため）
		if t.TrashedAt <= 0 || now.Sub(time.UnixMilli(t.TrashedAt)) < trashRetention {
			continue
		}
		if _, err := srv.purgeTrashed(ctx, id, t); err != nil {
			errs = append(errs, fmt.Errorf("録画 %d: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

// refreshTrashedVideoFiles はゴミ箱の録画のファイルの ID を入れ直す。
// ファイルの ID を覚える前に入れた録画と、入れたあとにファイルが増えた録画（終わりかけのエンコード）のため
func (srv *Server) refreshTrashedVideoFiles(ctx context.Context) error {
	var errs []error
	for id, t := range srv.store.Trash() {
		rec, err := srv.fetchTrashRecorded(ctx, id)
		if errors.Is(err, errRecordedNotFound) {
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("録画 %d: %w", id, err))
			continue
		}
		// 別の録画になっていたら、その録画のファイルを読めなくしない（消すときにゴミ箱から出す）
		if rec.StartAt != t.StartAt {
			continue
		}
		if err := srv.store.SetTrashedVideoFiles(id, rec.videoFileIDs()); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// recordedFilterParams は録画一覧を絞り込むクエリ。どれもなければ、ゴミ箱の録画は全部一覧に含まれる
var recordedFilterParams = []string{"keyword", "ruleId", "channelId", "genre", "hasOriginalFile"}

// listRecordedWithoutTrash は録画一覧（GET /api/recorded）をゴミ箱の録画を除いてから offset と limit で切り出す。
// EPGStation が切り出したページから除くと、ページの件数が欠けたり、最後の録画に届かなくなったりするため。
// EPGStation の録画を 100 件ずつ読み、要るところまで集める
func (srv *Server) listRecordedWithoutTrash(w http.ResponseWriter, r *http.Request, trash map[int64]store.Trashed) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	offset = max(offset, 0)
	limit, err := strconv.Atoi(q.Get("limit"))
	if err != nil || limit <= 0 {
		limit = math.MaxInt - offset
	}
	filtered := false
	for _, key := range recordedFilterParams {
		filtered = filtered || q.Get(key) != ""
	}

	const chunk = 100
	var kept []json.RawMessage
	epgTotal, scanned, trashedSeen := 0, 0, 0
	for {
		q.Set("offset", strconv.Itoa(scanned))
		q.Set("limit", strconv.Itoa(chunk))
		u := srv.cfg.EPGStationURL.JoinPath("/api/recorded")
		u.RawQuery = q.Encode()
		var page struct {
			Records []json.RawMessage `json:"records"`
			Total   int               `json:"total"`
		}
		if err := srv.getJSON(r.Context(), u, &page); err != nil {
			writeError(w, http.StatusBadGateway, "EPGStation に接続できません")
			return
		}
		epgTotal = page.Total
		scanned += len(page.Records)
		for _, raw := range page.Records {
			var rec struct {
				ID int64 `json:"id"`
			}
			if json.Unmarshal(raw, &rec) != nil {
				continue
			}
			if _, ok := trash[rec.ID]; ok {
				trashedSeen++
				continue
			}
			kept = append(kept, raw)
		}
		done := len(page.Records) < chunk || scanned >= page.Total
		// 絞り込みがなければ total はゴミ箱の数から分かるので、ページの分だけ読めばよい
		if done || (!filtered && len(kept) >= offset+limit) {
			break
		}
	}
	total := epgTotal - trashedSeen
	if scanned < epgTotal {
		total = max(epgTotal-len(trash), len(kept))
	}
	start := min(offset, len(kept))
	records := kept[start : start+min(limit, len(kept)-start)]
	if records == nil {
		records = []json.RawMessage{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"records": records, "total": max(total, 0)})
}
