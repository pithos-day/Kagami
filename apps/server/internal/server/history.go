package server

import (
	"bytes"
	"context"
	"errors"
	"image"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/atomicfile"
	"github.com/pithos-day/kagami/apps/server/internal/store"
)

const (
	// 履歴のサムネイルは画面側で 320×180 の JPEG にしてから送る
	maxHistoryThumbnailBytes = 512 << 10
	maxHistoryThumbnailSide  = 1024
	historyInterval          = time.Hour
)

// historyThumbnailPath は履歴のサムネイルの置き場所（ユーザーごとのディレクトリに履歴の ID で置く）
func (srv *Server) historyThumbnailPath(userID, id string) string {
	// ID は store が作る 16 進数の文字列だが、念のためパスとして解釈させない
	return filepath.Join(srv.historyUserDir(userID), filepath.Base(id)+".jpg")
}

func (srv *Server) historyUserDir(userID string) string {
	return filepath.Join(srv.cfg.HistoryDir, filepath.Base(userID))
}

// removeHistoryThumbnails は消した履歴のサムネイルを消す（なくてもよい）
func (srv *Server) removeHistoryThumbnails(userID string, ids []string) {
	if srv.cfg.HistoryDir == "" {
		return
	}
	for _, id := range ids {
		if err := os.Remove(srv.historyThumbnailPath(userID, id)); err != nil && !errors.Is(err, os.ErrNotExist) {
			srv.cfg.Logger.Warn("履歴のサムネイルを消せません", "err", err)
		}
	}
}

func writeHistoryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrHistoryNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrInvalidHistory), errors.Is(err, store.ErrInvalidHistoryRetention):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeStoreError(w, err)
	}
}

// history は自分の視聴履歴と、残す日数
func (srv *Server) history(w http.ResponseWriter, r *http.Request) {
	entries := srv.store.History(userFrom(r.Context()).ID)
	if entries == nil {
		entries = []store.HistoryEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"entries":       entries,
		"retentionDays": srv.store.HistoryRetentionDays(),
	})
}

// recordHistory は見た番組を記録する。番組の情報は画面から受け取る（自分の履歴にしか入らない）
func (srv *Server) recordHistory(w http.ResponseWriter, r *http.Request) {
	var e store.HistoryEntry
	if !readJSON(w, r, &e) {
		return
	}
	u := userFrom(r.Context())
	saved, removed, err := srv.store.RecordHistory(u.ID, e)
	if err != nil {
		writeHistoryError(w, err)
		return
	}
	srv.removeHistoryThumbnails(u.ID, removed)
	writeJSON(w, http.StatusOK, saved)
}

// putHistoryThumbnail は自分の履歴のサムネイルを保存する。JPEG だけを受け付け、中身が画像であることを確かめる
func (srv *Server) putHistoryThumbnail(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	id := r.PathValue("id")
	if _, ok := srv.store.HistoryEntry(u.ID, id); !ok {
		writeHistoryError(w, store.ErrHistoryNotFound)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxHistoryThumbnailBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "サムネイルが大きすぎます")
		return
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || format != "jpeg" {
		writeError(w, http.StatusBadRequest, "JPEG の画像を送ってください")
		return
	}
	if cfg.Width > maxHistoryThumbnailSide || cfg.Height > maxHistoryThumbnailSide {
		writeError(w, http.StatusBadRequest, "サムネイルが大きすぎます")
		return
	}
	if err := atomicfile.Write(srv.historyThumbnailPath(u.ID, id), body); err != nil {
		srv.cfg.Logger.Error("履歴のサムネイルを保存できません", "err", err)
		writeError(w, http.StatusInternalServerError, "サムネイルを保存できません")
		return
	}
	entry, err := srv.store.SetHistoryThumbnail(u.ID, id, time.Now().UnixMilli())
	if err != nil {
		// 保存している間に履歴が消された
		srv.removeHistoryThumbnails(u.ID, []string{id})
		writeHistoryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

// historyThumbnail は自分の履歴のサムネイル
func (srv *Server) historyThumbnail(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	id := r.PathValue("id")
	entry, ok := srv.store.HistoryEntry(u.ID, id)
	if !ok || entry.Thumbnail == 0 {
		writeError(w, http.StatusNotFound, "サムネイルがありません")
		return
	}
	b, err := os.ReadFile(srv.historyThumbnailPath(u.ID, id))
	if err != nil {
		writeError(w, http.StatusNotFound, "サムネイルがありません")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// URL に保存した時刻を付けて読むので、長くキャッシュしてよい
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	_, _ = w.Write(b)
}

// deleteHistory は自分の履歴を 1 件消す
func (srv *Server) deleteHistory(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	id := r.PathValue("id")
	if err := srv.store.DeleteHistory(u.ID, id); err != nil {
		writeHistoryError(w, err)
		return
	}
	srv.removeHistoryThumbnails(u.ID, []string{id})
	w.WriteHeader(http.StatusNoContent)
}

func (srv *Server) historySettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]int{"retentionDays": srv.store.HistoryRetentionDays()})
}

// updateHistorySettings は残す日数を変える。短くしたら、過ぎた履歴をすぐ消す
func (srv *Server) updateHistorySettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RetentionDays int `json:"retentionDays"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if err := srv.store.SetHistoryRetentionDays(body.RetentionDays); err != nil {
		writeHistoryError(w, err)
		return
	}
	if err := srv.pruneHistory(time.Now()); err != nil {
		srv.cfg.Logger.Warn("期限の過ぎた視聴履歴を消せません", "err", err)
	}
	srv.historySettings(w, r)
}

// pruneHistory は保持期間を過ぎた履歴をサムネイルごと消す
func (srv *Server) pruneHistory(now time.Time) error {
	removed, err := srv.store.PruneHistory(now.UnixMilli())
	for userID, ids := range removed {
		srv.removeHistoryThumbnails(userID, ids)
	}
	return err
}

// KeepHistory は保持期間を過ぎた視聴履歴を定期的に消す
func KeepHistory(ctx context.Context, cfg Config, s *store.Store) {
	srv := &Server{cfg: cfg, store: s}
	runEvery(ctx, cfg.Logger, historyInterval, func(warn func(string, error)) {
		warn("期限の過ぎた視聴履歴を消せません", srv.pruneHistory(time.Now()))
	})
}
