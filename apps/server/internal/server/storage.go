package server

import (
	"context"
	"errors"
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
	// 上限を超えても知らせるだけの設定のとき、合計を使い回す時間
	warnUsageTTL = 5 * time.Minute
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

// usageRecorded は容量を数えるときに EPGStation から読む録画の情報
type usageRecorded struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	StartAt     int64  `json:"startAt"`
	IsRecording bool   `json:"isRecording"`
	IsProtected bool   `json:"isProtected"`
	VideoFiles  []struct {
		Size int64 `json:"size"`
	} `json:"videoFiles"`
}

// recordedUsage は録画ファイルの合計の大きさ。maxAge より新しく数えたものがあれば使い回す
func (srv *Server) recordedUsage(ctx context.Context, maxAge time.Duration) (storageUsage, error) {
	c := &srv.usage
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.at.IsZero() && time.Since(c.at) < maxAge {
		return c.usage, nil
	}
	recs, err := listAllRecorded[usageRecorded](ctx, srv)
	if err != nil {
		return storageUsage{}, err
	}
	var usage storageUsage
	for _, r := range recs {
		f := recordedFile{ID: r.ID, Name: r.Name, StartAt: r.StartAt, IsRecording: r.IsRecording, IsProtected: r.IsProtected}
		for _, v := range r.VideoFiles {
			f.Size += v.Size
		}
		usage.Used += f.Size
		usage.Files = append(usage.Files, f)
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
	clipCount, clipBytes := srv.clipsUsage()
	writeJSON(w, http.StatusOK, map[string]any{
		// クリップは server のデータの下にあり、録画の容量の上限には数えない
		"clips":  map[string]int64{"count": int64(clipCount), "bytes": clipBytes},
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
	runEvery(ctx, cfg.Logger, storageInterval, func(warn func(string, error)) {
		warn("録画の容量の上限を確かめられません", srv.enforceStorageLimit(ctx, time.Now()))
	})
}

func (srv *Server) enforceStorageLimit(ctx context.Context, now time.Time) error {
	limit := srv.store.StorageLimit()
	if limit.Bytes == 0 {
		return srv.store.ForgetNotified(notifiedStorage)
	}
	// warn は知らせるだけなので、数えるのはときどきでよい
	maxAge := time.Duration(0)
	if limit.Action == store.LimitWarn {
		maxAge = warnUsageTTL
	}
	usage, err := srv.recordedUsage(ctx, maxAge)
	if err != nil {
		return err
	}
	isOver := over(limit, usage.Used)
	var notifyErr error
	// remove は上限に合わせて消し続ける設定なので、超えても知らせない
	if limit.Action != store.LimitRemove {
		notifyErr = srv.notifyStorageLimit(ctx, limit.Action, isOver)
	}
	if !isOver {
		return notifyErr
	}
	switch limit.Action {
	case store.LimitBlock:
		return errors.Join(notifyErr, srv.blockUpcoming(ctx, now))
	case store.LimitRemove:
		return srv.removeOldest(ctx, usage, limit.Bytes, now)
	}
	return notifyErr
}

// blockUpcoming はもうすぐ始まる予約を止める。ルールの予約は除外になり、手動の予約は取り消される
func (srv *Server) blockUpcoming(ctx context.Context, now time.Time) error {
	var reserves struct {
		Reserves []notifyReserve `json:"reserves"`
	}
	u := srv.cfg.EPGStationURL.JoinPath("/api/reserves")
	u.RawQuery = "type=normal&isHalfWidth=true&limit=1000"
	if err := srv.getJSON(ctx, u, &reserves); err != nil {
		return err
	}
	var errs []error
	var stopped []notifyReserve
	for _, r := range reserves.Reserves {
		start := time.UnixMilli(r.StartAt)
		if start.Before(now) || start.After(now.Add(blockAhead)) {
			continue
		}
		if err := srv.epgDo(ctx, http.MethodDelete, "/api/reserves/"+strconv.FormatInt(r.ID, 10)); err != nil {
			errs = append(errs, err)
			continue
		}
		kind := store.StorageEventCanceled
		if r.RuleID != nil {
			kind = store.StorageEventSkipped
		}
		srv.cfg.CanceledReserves.add(r.ID, now)
		stopped = append(stopped, r)
		srv.cfg.Logger.Info("録画の容量が上限を超えているので予約を止めました", "reserveId", r.ID, "name", r.Name)
		errs = append(errs, srv.store.AddStorageEvent(store.StorageEvent{At: now.UnixMilli(), Kind: kind, Name: r.Name}))
	}
	// 知らせるのは、始まる前に全部を止めてから（送るのに時間がかかることがある）
	owners := srv.store.Owners()
	for _, r := range stopped {
		srv.notify(ctx, notifyRecordFailed, notification{
			Title: "容量の上限を超えているので、録画しません", Body: r.describe(), URL: "/recorded", Tag: r.key(notifiedRecord),
		}, r.owner(owners))
	}
	return errors.Join(errs...)
}

// removeOldest は上限に収まるまで録画を消す。ゴミ箱の録画を入れた古い順に先に消し、
// 足りなければ保護されていない録画を古い順に消す
func (srv *Server) removeOldest(ctx context.Context, usage storageUsage, limitBytes int64, now time.Time) error {
	trash := srv.store.Trash()
	used := usage.Used
	var errs []error
	for _, f := range removalOrder(usage.Files, trash) {
		if used <= limitBytes {
			break
		}
		logMsg, outcome, err := srv.removeForLimit(ctx, f, trash)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		// 消さずに残した録画（ゴミ箱に入れたときと別の録画）は、容量が空いていない
		if outcome == purgeKept {
			continue
		}
		used -= f.Size
		// すでになかった録画は、容量は空いているが、ここで消したわけではないので記録に残さない
		if outcome == purgeGone {
			continue
		}
		srv.cfg.Logger.Info(logMsg, "recordedId", f.ID, "name", f.Name)
		errs = append(errs, srv.store.AddStorageEvent(store.StorageEvent{At: now.UnixMilli(), Kind: store.StorageEventRemoved, Name: f.Name}))
	}
	srv.forgetUsage()
	return errors.Join(errs...)
}

// removalOrder は容量の上限のために消す録画を、消す順に並べる。
// ゴミ箱の録画を入れた古い順に並べ、そのあとに保護されていない録画（録画中を除く）を古い順に並べる
func removalOrder(files []recordedFile, trash map[int64]store.Trashed) []recordedFile {
	byStart := append([]recordedFile{}, files...)
	sort.Slice(byStart, func(i, j int) bool { return byStart[i].StartAt < byStart[j].StartAt })
	var trashed, unprotected []recordedFile
	for _, f := range byStart {
		if _, ok := trash[f.ID]; ok {
			trashed = append(trashed, f)
		} else if !f.IsProtected && !f.IsRecording {
			unprotected = append(unprotected, f)
		}
	}
	sort.SliceStable(trashed, func(i, j int) bool { return trash[trashed[i].ID].TrashedAt < trash[trashed[j].ID].TrashedAt })
	return append(trashed, unprotected...)
}

// removeForLimit は容量の上限のために録画を 1 本消し、消したときのログの文言を返す。
// ゴミ箱の録画は purgeTrashed で消す（別の録画になっていたら消さずにゴミ箱から出す）
func (srv *Server) removeForLimit(ctx context.Context, f recordedFile, trash map[int64]store.Trashed) (string, purgeOutcome, error) {
	if t, ok := trash[f.ID]; ok {
		outcome, err := srv.purgeTrashed(ctx, f.ID, t)
		return "録画の容量が上限を超えているのでゴミ箱の録画を消しました", outcome, err
	}
	if err := srv.epgDo(ctx, http.MethodDelete, recordedAPIPath(f.ID)); err != nil {
		return "", purgeKept, err
	}
	srv.forgetRecorded(f.ID)
	return "録画の容量が上限を超えているので録画を消しました", purgeRemoved, nil
}
