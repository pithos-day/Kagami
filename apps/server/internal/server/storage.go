package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

const (
	// 録画の合計は EPGStation に全件を問い合わせて数えるので、しばらく使い回す
	usageTTL = 30 * time.Second
	// 上限を見張る間隔
	storageInterval = 30 * time.Second
	// block のとき、この時間内に始まる予約を止める（始まってしまうと止められないため、早めに見る）
	blockAhead = 3 * time.Minute
)

type recordedFile struct {
	ID          int64
	Name        string
	StartAt     int64
	IsRecording bool
	IsProtected bool
	Size        int64
}

type storageUsage struct {
	Used  int64
	Files []recordedFile
}

type usageCache struct {
	mu    sync.Mutex
	at    time.Time
	usage storageUsage
}

// recordedUsage は録画ファイルの合計の大きさ。maxAge より新しく数えたものがあれば使い回す
func (srv *Server) recordedUsage(ctx context.Context, maxAge time.Duration) (storageUsage, error) {
	c := &srv.usage
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.at.IsZero() && time.Since(c.at) < maxAge {
		return c.usage, nil
	}
	var usage storageUsage
	const pageSize = 100
	for offset := 0; ; offset += pageSize {
		var page struct {
			Records []struct {
				ID          int64  `json:"id"`
				Name        string `json:"name"`
				StartAt     int64  `json:"startAt"`
				IsRecording bool   `json:"isRecording"`
				IsProtected bool   `json:"isProtected"`
				VideoFiles  []struct {
					Size int64 `json:"size"`
				} `json:"videoFiles"`
			} `json:"records"`
			Total int `json:"total"`
		}
		u := srv.cfg.EPGStationURL.JoinPath("/api/recorded")
		u.RawQuery = "isHalfWidth=true&limit=" + strconv.Itoa(pageSize) + "&offset=" + strconv.Itoa(offset)
		if err := srv.getJSON(ctx, u, &page); err != nil {
			return storageUsage{}, err
		}
		for _, r := range page.Records {
			f := recordedFile{ID: r.ID, Name: r.Name, StartAt: r.StartAt, IsRecording: r.IsRecording, IsProtected: r.IsProtected}
			for _, v := range r.VideoFiles {
				f.Size += v.Size
			}
			usage.Used += f.Size
			usage.Files = append(usage.Files, f)
		}
		if len(page.Records) < pageSize || offset+pageSize >= page.Total {
			break
		}
	}
	c.at, c.usage = time.Now(), usage
	return usage, nil
}

func (srv *Server) forgetUsage() {
	srv.usage.mu.Lock()
	srv.usage.at = time.Time{}
	srv.usage.mu.Unlock()
}

func over(limit store.StorageLimit, used int64) bool {
	return limit.Bytes > 0 && used > limit.Bytes
}

// storage は録画の合計と上限。フロントエンドはこれで予約できるかを先に判定する
func (srv *Server) storage(w http.ResponseWriter, r *http.Request) {
	usage, err := srv.recordedUsage(r.Context(), usageTTL)
	if err != nil {
		writeError(w, http.StatusBadGateway, "EPGStation に接続できません")
		return
	}
	limit := srv.store.StorageLimit()
	writeJSON(w, http.StatusOK, map[string]any{
		"used":   usage.Used,
		"limit":  limit,
		"over":   over(limit, usage.Used),
		"events": srv.store.StorageEvents(),
	})
}

func (srv *Server) updateStorageLimit(w http.ResponseWriter, r *http.Request) {
	var l store.StorageLimit
	if !readJSON(w, r, &l) {
		return
	}
	if err := srv.store.SetStorageLimit(l); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	srv.storage(w, r)
}

// reserveBlocked は上限を超えていて新しい予約を受け付けないとき、その理由を返す
func (srv *Server) reserveBlocked(ctx context.Context) string {
	limit := srv.store.StorageLimit()
	if limit.Bytes == 0 || limit.Action != store.LimitBlock {
		return ""
	}
	usage, err := srv.recordedUsage(ctx, usageTTL)
	if err != nil || !over(limit, usage.Used) {
		return "" // 数えられないときは EPGStation に任せる
	}
	return "録画の容量が上限を超えているので、新しく予約できません"
}

// KeepStorageLimit は ctx が終わるまで、録画の容量の上限を見張る
func KeepStorageLimit(ctx context.Context, cfg Config, s *store.Store) {
	srv := &Server{cfg: cfg, store: s, client: &http.Client{Timeout: 10 * time.Second}}
	t := time.NewTicker(storageInterval)
	defer t.Stop()
	for {
		if err := srv.enforceStorageLimit(ctx, time.Now()); err != nil {
			cfg.Logger.Warn("録画の容量の上限を確かめられません", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (srv *Server) enforceStorageLimit(ctx context.Context, now time.Time) error {
	limit := srv.store.StorageLimit()
	if limit.Bytes == 0 || limit.Action == store.LimitWarn {
		return nil
	}
	usage, err := srv.recordedUsage(ctx, 0)
	if err != nil {
		return err
	}
	if !over(limit, usage.Used) {
		return nil
	}
	switch limit.Action {
	case store.LimitBlock:
		return srv.blockUpcoming(ctx, now)
	case store.LimitRemove:
		return srv.removeOldest(ctx, usage, limit.Bytes, now)
	}
	return nil
}

// blockUpcoming はもうすぐ始まる予約を止める。ルールの予約は除外になり、手動の予約は取り消される
func (srv *Server) blockUpcoming(ctx context.Context, now time.Time) error {
	var reserves struct {
		Reserves []struct {
			ID      int64  `json:"id"`
			RuleID  *int64 `json:"ruleId"`
			Name    string `json:"name"`
			StartAt int64  `json:"startAt"`
		} `json:"reserves"`
	}
	u := srv.cfg.EPGStationURL.JoinPath("/api/reserves")
	u.RawQuery = "type=normal&isHalfWidth=true&limit=1000"
	if err := srv.getJSON(ctx, u, &reserves); err != nil {
		return err
	}
	var errs []error
	for _, r := range reserves.Reserves {
		start := time.UnixMilli(r.StartAt)
		if start.Before(now) || start.After(now.Add(blockAhead)) {
			continue
		}
		if err := srv.deleteEPG(ctx, "/api/reserves/"+strconv.FormatInt(r.ID, 10)); err != nil {
			errs = append(errs, err)
			continue
		}
		kind := "canceled"
		if r.RuleID != nil {
			kind = "skipped"
		}
		srv.cfg.Logger.Info("録画の容量が上限を超えているので予約を止めました", "reserveId", r.ID, "name", r.Name)
		errs = append(errs, srv.store.AddStorageEvent(store.StorageEvent{At: now.UnixMilli(), Kind: kind, Name: r.Name}))
	}
	return errors.Join(errs...)
}

// removeOldest は上限に収まるまで録画を消す。ゴミ箱の録画を入れた古い順に先に消し、
// 足りなければ保護されていない録画を古い順に消す
func (srv *Server) removeOldest(ctx context.Context, usage storageUsage, limit int64, now time.Time) error {
	files := append([]recordedFile{}, usage.Files...)
	sort.Slice(files, func(i, j int) bool { return files[i].StartAt < files[j].StartAt })
	used := usage.Used
	var errs []error

	trash := srv.store.Trash()
	trashed := make([]recordedFile, 0, len(trash))
	for _, f := range files {
		if _, ok := trash[f.ID]; ok {
			trashed = append(trashed, f)
		}
	}
	sort.SliceStable(trashed, func(i, j int) bool { return trash[trashed[i].ID].TrashedAt < trash[trashed[j].ID].TrashedAt })
	for _, f := range trashed {
		if used <= limit {
			break
		}
		if err := srv.purgeTrashed(ctx, f.ID, trash[f.ID]); err != nil {
			errs = append(errs, err)
			continue
		}
		used -= f.Size
		srv.cfg.Logger.Info("録画の容量が上限を超えているのでゴミ箱の録画を消しました", "recordedId", f.ID, "name", f.Name)
		errs = append(errs, srv.store.AddStorageEvent(store.StorageEvent{At: now.UnixMilli(), Kind: "removed", Name: f.Name}))
	}

	for _, f := range files {
		if used <= limit {
			break
		}
		if _, ok := trash[f.ID]; ok || f.IsProtected || f.IsRecording {
			continue
		}
		if err := srv.deleteEPG(ctx, "/api/recorded/"+strconv.FormatInt(f.ID, 10)); err != nil {
			errs = append(errs, err)
			continue
		}
		srv.forgetRecorded(f.ID)
		used -= f.Size
		srv.cfg.Logger.Info("録画の容量が上限を超えているので録画を消しました", "recordedId", f.ID, "name", f.Name)
		errs = append(errs, srv.store.AddStorageEvent(store.StorageEvent{At: now.UnixMilli(), Kind: "removed", Name: f.Name}))
	}
	srv.forgetUsage()
	return errors.Join(errs...)
}

func (srv *Server) deleteEPG(ctx context.Context, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, srv.cfg.EPGStationURL.JoinPath(path).String(), nil)
	if err != nil {
		return err
	}
	res, err := srv.client.Do(req)
	if err != nil {
		return err
	}
	res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("EPGStation: DELETE %s: %s", path, res.Status)
	}
	return nil
}
