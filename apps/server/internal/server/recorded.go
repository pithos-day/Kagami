package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

const (
	ownersInterval        = time.Minute
	ownersCleanupInterval = time.Hour
)

// KeepRecordedOwners は ctx が終わるまで、録画中の番組を予約と突き合わせて、予約した人を録画に記録する。
// EPGStation の録画には予約の ID が残らないので、予約がまだある録画中に決める。
// ルールでフォルダを指定した録画はそのフォルダに入れる。
// 1 時間ごとに、EPGStation で消された録画の記録とファイル（コメントを含む）も片付ける
func KeepRecordedOwners(ctx context.Context, cfg Config, s *store.Store) {
	srv := &Server{cfg: cfg, store: s, client: &http.Client{Timeout: 10 * time.Second}}
	var lastCleanup time.Time
	runEvery(ctx, cfg.Logger, ownersInterval, func(warn func(string, error)) {
		warn("録画を予約した人を決められません", srv.stepOwners(ctx))
		full := time.Since(lastCleanup) >= ownersCleanupInterval
		warn("録画をルールのフォルダに入れられません", srv.stepFolders(ctx, full))
		if full {
			lastCleanup = time.Now()
			warn("消えた録画の記録とファイルを片付けられません", srv.cleanupRecorded(ctx))
		}
	})
}

// runEvery は tick をすぐに 1 回呼び、そのあと ctx が終わるまで interval ごとに呼ぶ。
// tick は失敗を warn に渡す。warn は logger に出すが、ctx が終わったあと（止めたとき）の失敗は出さない
func runEvery(ctx context.Context, logger *slog.Logger, interval time.Duration, tick func(warn func(msg string, err error))) {
	warn := func(msg string, err error) {
		if err != nil && ctx.Err() == nil {
			logger.Warn(msg, "err", err)
		}
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		tick(warn)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

type reserveSlot struct {
	ID        int64  `json:"id"`
	RuleID    *int64 `json:"ruleId"`
	ChannelID int64  `json:"channelId"`
	StartAt   int64  `json:"startAt"`
}

func (srv *Server) stepOwners(ctx context.Context) error {
	var recs struct {
		Records []recordingProgram `json:"records"`
	}
	u := srv.cfg.EPGStationURL.JoinPath("/api/recording")
	u.RawQuery = "isHalfWidth=true"
	if err := srv.getJSON(ctx, u, &recs); err != nil {
		return fmt.Errorf("録画中の一覧: %w", err)
	}
	var todo []recordingProgram
	for _, r := range recs.Records {
		if !srv.store.HasRecordedOwner(r.ID) {
			todo = append(todo, r)
		}
	}
	if len(todo) == 0 {
		return nil
	}
	var reserves struct {
		Reserves []reserveSlot `json:"reserves"`
	}
	u = srv.cfg.EPGStationURL.JoinPath("/api/reserves")
	u.RawQuery = "isHalfWidth=true&type=all&limit=10000"
	if err := srv.getJSON(ctx, u, &reserves); err != nil {
		return fmt.Errorf("予約の一覧: %w", err)
	}
	return srv.matchOwners(todo, reserves.Reserves)
}

// matchOwners は録画中の番組と同じチャンネル・開始時刻の予約を探し、その予約（ルールの予約ならルール）を作った人を記録する
func (srv *Server) matchOwners(recs []recordingProgram, reserves []reserveSlot) error {
	owners := srv.store.Owners()
	var errs []error
	for _, r := range recs {
		for _, rv := range reserves {
			if rv.ChannelID != r.ChannelID || rv.StartAt != r.StartAt {
				continue
			}
			owner, ok := owners.Reserves[strconv.FormatInt(rv.ID, 10)]
			if !ok && rv.RuleID != nil {
				owner, ok = owners.Rules[strconv.FormatInt(*rv.RuleID, 10)]
			}
			if !ok {
				break // Kagami の外で作った予約
			}
			if err := srv.store.SetRecordedOwner(r.ID, owner); err != nil {
				errs = append(errs, err)
			}
			break
		}
	}
	return errors.Join(errs...)
}

// forgetRecorded は録画を消したときに、その録画のコメント・字幕と副音声と、予約した人・お気に入り・視聴位置・エンコードの記録も消す
func (srv *Server) forgetRecorded(id int64) {
	srv.removeArchiveFiles(id)
	if srv.store != nil {
		if err := srv.store.ForgetRecorded(id); err != nil {
			srv.cfg.Logger.Warn("録画の記録を消せません", "recordedId", id, "err", err)
		}
	}
	if srv.cfg.CommentsDir == "" {
		return
	}
	for _, path := range []string{srv.savedCommentsPath(id), srv.pendingCommentsPath(id)} {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			srv.cfg.Logger.Warn("録画のコメントを消せません", "recordedId", id, "err", err)
		}
	}
}

// cleanupRecorded は EPGStation で消された録画の、Kagami 側の記録とファイルを forgetRecorded で全部消す。
// 調べるのは store に記録がある録画と、コメントのファイルがある録画（実況の設定がなくても片付ける）
func (srv *Server) cleanupRecorded(ctx context.Context) error {
	commentIDs, listErr := srv.commentRecordedIDs()
	ids := append(srv.store.KnownRecorded(), commentIDs...)
	slices.Sort(ids)
	for _, id := range slices.Compact(ids) {
		found, err := srv.recordedExists(ctx, id)
		if err != nil {
			return err
		}
		if !found {
			srv.forgetRecorded(id)
		}
	}
	return listErr
}

// recordedExists は EPGStation に録画がまだあるか。404 のときだけ「ない」とし、
// ほかの失敗の返事は「ある」として扱う（一時的な失敗で記録を片付けないため）
func (srv *Server) recordedExists(ctx context.Context, id int64) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.cfg.EPGStationURL.JoinPath(recordedAPIPath(id)).String(), nil)
	if err != nil {
		return false, err
	}
	res, err := srv.client.Do(req)
	if err != nil {
		return false, err
	}
	res.Body.Close()
	return res.StatusCode != http.StatusNotFound, nil
}

// listAllRecorded は EPGStation の録画を 100 件ずつ全部読む。T は 1 件の録画の JSON を読む型
func listAllRecorded[T any](ctx context.Context, srv *Server) ([]T, error) {
	return listRecorded[T](ctx, srv, "")
}

// listRecorded は EPGStation の録画を filter（ruleId=1 など）で絞って 100 件ずつ全部読む
func listRecorded[T any](ctx context.Context, srv *Server, filter string) ([]T, error) {
	const pageSize = 100
	var all []T
	for offset := 0; ; offset += pageSize {
		var page struct {
			Records []T `json:"records"`
			Total   int `json:"total"`
		}
		u := srv.cfg.EPGStationURL.JoinPath("/api/recorded")
		u.RawQuery = fmt.Sprintf("isHalfWidth=true&limit=%d&offset=%d", pageSize, offset)
		if filter != "" {
			u.RawQuery += "&" + filter
		}
		if err := srv.getJSON(ctx, u, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Records...)
		if len(page.Records) < pageSize || len(all) >= page.Total {
			return all, nil
		}
	}
}

// recordedMeta は録画ごとの予約した人・お気に入りの数と、自分のお気に入り・視聴位置
// エンコードが終わった録画の TS をいつ消すかを画面に出せるよう、残す時間も返す
func (srv *Server) recordedMeta(w http.ResponseWriter, r *http.Request) {
	var since *int64
	if srv.cfg.Archive {
		v := srv.archiveSince()
		since = &v
	}
	writeJSON(w, http.StatusOK, struct {
		store.RecordedMeta
		// 録画 ID → 保存した実況コメントの数
		Comments             map[string]int `json:"comments"`
		ArchiveTSRetentionMs int64          `json:"archiveTsRetentionMs"`
		// これより前に終わった録画は、自動ではエンコードしない（Unix ミリ秒）。エンコードを切っていれば省く
		ArchiveSince *int64 `json:"archiveSince,omitempty"`
	}{srv.store.RecordedMeta(userFrom(r.Context()).ID), srv.commentCounts(), srv.cfg.ArchiveTSRetention.Milliseconds(), since})
}

func recordedID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "録画の ID が正しくありません")
		return 0, false
	}
	return id, true
}

func (srv *Server) setFavorite(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := recordedID(w, r)
		if !ok {
			return
		}
		if err := srv.store.SetFavorite(id, userFrom(r.Context()).ID, on); err != nil {
			writeStoreError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (srv *Server) putProgress(w http.ResponseWriter, r *http.Request) {
	id, ok := recordedID(w, r)
	if !ok {
		return
	}
	var body struct {
		Position float64 `json:"position"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if err := srv.store.SetProgress(userFrom(r.Context()).ID, id, body.Position); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
