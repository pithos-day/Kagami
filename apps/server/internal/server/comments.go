package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// 録画の実況コメントを保存する。
// NX-Jikkyo は番組の履歴を持たない（いま放送中と次の番組だけ）ので、どの実況チャンネルの番組かは
// 録画中に決めて <録画 ID>.pending.json に書いておき、録画が終わったらその時間のコメントを
// <録画 ID>.json に保存する。どちらも server のデータの下に置く（EPGStation の録画には触らない）

const (
	commentsInterval = time.Minute
	// 録画が見つからなくなったコメントを消す間隔
	commentsCleanupInterval = time.Hour
	// 保存に失敗し続けたらあきらめる（NX-Jikkyo が長く止まっているなど）
	commentsGiveUp = 48 * time.Hour
	// 1 日分のスレッドは数十 MB になることがある
	threadTimeout = 2 * time.Minute
)

// pendingComments は録画中に決めた実況チャンネル
type pendingComments struct {
	RecordedID int64     `json:"recordedId"`
	JikkyoID   string    `json:"jikkyoId"`
	JikkyoName string    `json:"jikkyoName"`
	StartAt    int64     `json:"startAt"`
	EndAt      int64     `json:"endAt"`
	MatchedAt  time.Time `json:"matchedAt"`
}

// savedComment は保存するコメント（投稿時刻はミリ秒）
type savedComment struct {
	At   int64  `json:"at"`
	Mail string `json:"mail,omitempty"`
	Text string `json:"text"`
}

type savedComments struct {
	JikkyoID   string         `json:"jikkyoId"`
	JikkyoName string         `json:"jikkyoName"`
	Comments   []savedComment `json:"comments"`
}

func (srv *Server) commentsPath(id int64, pending bool) string {
	name := strconv.FormatInt(id, 10)
	if pending {
		name += ".pending"
	}
	return filepath.Join(srv.cfg.CommentsDir, name+".json")
}

func readJSONFile(name string, v any) error {
	b, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func writeJSONFile(name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	return writeFileAtomic(name, b)
}

func exists(name string) bool {
	_, err := os.Stat(name)
	return err == nil
}

// forgetRecorded は録画を消したときに、その録画のコメントと、予約した人・お気に入り・視聴位置の記録も消す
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
	for _, pending := range []bool{false, true} {
		if err := os.Remove(srv.commentsPath(id, pending)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			srv.cfg.Logger.Warn("録画のコメントを消せません", "recordedId", id, "err", err)
		}
	}
}

// KeepRecordingComments は ctx が終わるまで、録画中の番組の実況チャンネルを決め、終わった録画のコメントを保存する
func KeepRecordingComments(ctx context.Context, cfg Config, s *store.Store) {
	if cfg.CommentsDir == "" || cfg.JikkyoURL == nil {
		return
	}
	srv := &Server{cfg: cfg, store: s, client: &http.Client{Timeout: 10 * time.Second}}
	t := time.NewTicker(commentsInterval)
	defer t.Stop()
	var lastCleanup time.Time
	for {
		if err := srv.stepComments(ctx, time.Now()); err != nil {
			cfg.Logger.Warn("録画のコメントを保存できません", "err", err)
		}
		if time.Since(lastCleanup) >= commentsCleanupInterval {
			lastCleanup = time.Now()
			if err := srv.cleanupComments(ctx); err != nil {
				cfg.Logger.Warn("消えた録画のコメントを片付けられません", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

type recordingProgram struct {
	ID        int64  `json:"id"`
	ChannelID int64  `json:"channelId"`
	Name      string `json:"name"`
	StartAt   int64  `json:"startAt"`
	EndAt     int64  `json:"endAt"`
}

func (srv *Server) stepComments(ctx context.Context, now time.Time) error {
	var recs struct {
		Records []recordingProgram `json:"records"`
	}
	u := srv.cfg.EPGStationURL.JoinPath("/api/recording")
	u.RawQuery = "isHalfWidth=true"
	if err := srv.getJSON(ctx, u, &recs); err != nil {
		return fmt.Errorf("録画中の一覧: %w", err)
	}
	recording := map[int64]bool{}
	for _, r := range recs.Records {
		recording[r.ID] = true
	}

	if err := srv.matchRecordings(ctx, recs.Records, now); err != nil {
		srv.cfg.Logger.Warn("録画中の番組の実況を決められません", "err", err)
	}

	pendings, err := filepath.Glob(filepath.Join(srv.cfg.CommentsDir, "*.pending.json"))
	if err != nil {
		return err
	}
	var errs []error
	for _, name := range pendings {
		var p pendingComments
		if err := readJSONFile(name, &p); err != nil {
			errs = append(errs, err)
			continue
		}
		if recording[p.RecordedID] {
			continue
		}
		if err := srv.saveComments(ctx, p); err != nil {
			if now.Sub(p.MatchedAt) > commentsGiveUp {
				srv.cfg.Logger.Warn("録画のコメントの保存をあきらめます", "recordedId", p.RecordedID, "err", err)
				_ = os.Remove(name)
				continue
			}
			errs = append(errs, fmt.Errorf("録画 %d: %w", p.RecordedID, err))
			continue
		}
		_ = os.Remove(name)
	}
	return errors.Join(errs...)
}

// matchRecordings は、まだ決めていない録画中の番組の実況チャンネルを決める
func (srv *Server) matchRecordings(ctx context.Context, recs []recordingProgram, now time.Time) error {
	var todo []recordingProgram
	for _, r := range recs {
		if !exists(srv.commentsPath(r.ID, true)) && !exists(srv.commentsPath(r.ID, false)) {
			todo = append(todo, r)
		}
	}
	if len(todo) == 0 {
		return nil
	}
	var channels []struct {
		ID          int64  `json:"id"`
		ChannelType string `json:"channelType"`
	}
	if err := srv.getJSON(ctx, srv.cfg.EPGStationURL.JoinPath("/api/channels"), &channels); err != nil {
		return fmt.Errorf("チャンネルの一覧: %w", err)
	}
	types := map[int64]string{}
	for _, c := range channels {
		types[c.ID] = c.ChannelType
	}
	jikkyo, err := srv.fetchJikkyoChannels(ctx)
	if err != nil {
		return fmt.Errorf("NX-Jikkyo の番組情報: %w", err)
	}
	for _, r := range todo {
		w := watchingProgram{Name: r.Name, StartAt: time.UnixMilli(r.StartAt), ChannelType: types[r.ChannelID]}
		c, ok := findJikkyoChannel(w, jikkyo)
		if !ok {
			continue
		}
		p := pendingComments{RecordedID: r.ID, JikkyoID: c.ID, JikkyoName: c.Name, StartAt: r.StartAt, EndAt: r.EndAt, MatchedAt: now}
		if err := writeJSONFile(srv.commentsPath(r.ID, true), p); err != nil {
			return err
		}
		srv.cfg.Logger.Info("録画の実況チャンネルを決めました", "recordedId", r.ID, "name", r.Name, "jikkyo", c.ID)
	}
	return nil
}

type jikkyoThread struct {
	ID      int64  `json:"id"`
	StartAt string `json:"start_at"`
	EndAt   string `json:"end_at"`
}

// saveComments は録画の時間に投稿されたコメントを集めて保存する。スレッドは毎日 4 時に替わるので、重なるものを全部読む
func (srv *Server) saveComments(ctx context.Context, p pendingComments) error {
	start, end := time.UnixMilli(p.StartAt), time.UnixMilli(p.EndAt)
	var threads []jikkyoThread
	if err := srv.getJSON(ctx, srv.cfg.JikkyoURL.JoinPath("/api/v1/channels", p.JikkyoID, "threads"), &threads); err != nil {
		return fmt.Errorf("スレッドの一覧: %w", err)
	}
	out := savedComments{JikkyoID: p.JikkyoID, JikkyoName: p.JikkyoName, Comments: []savedComment{}}
	for _, th := range threads {
		from, ok1 := parseJikkyoTime(th.StartAt)
		to, ok2 := parseJikkyoTime(th.EndAt)
		if !ok1 || !ok2 || !from.Before(end) || !to.After(start) {
			continue
		}
		comments, err := srv.threadComments(ctx, th.ID)
		if err != nil {
			return fmt.Errorf("スレッド %d: %w", th.ID, err)
		}
		for _, c := range comments {
			if !c.At.Before(start) && c.At.Before(end) && c.Content != "" {
				out.Comments = append(out.Comments, savedComment{At: c.At.UnixMilli(), Mail: c.Mail, Text: c.Content})
			}
		}
	}
	// スレッドの一覧は新しい順なので、時刻順に並べ直す（再生では時刻順で探す）
	slices.SortStableFunc(out.Comments, func(a, b savedComment) int { return cmp.Compare(a.At, b.At) })
	if err := writeJSONFile(srv.commentsPath(p.RecordedID, false), out); err != nil {
		return err
	}
	srv.cfg.Logger.Info("録画のコメントを保存しました", "recordedId", p.RecordedID, "jikkyo", p.JikkyoID, "comments", len(out.Comments))
	return nil
}

type threadComment struct {
	// No はスレッドの中のコメント番号
	No      int64
	At      time.Time
	Mail    string
	Content string
}

func (srv *Server) threadComments(ctx context.Context, id int64) ([]threadComment, error) {
	ctx, cancel := context.WithTimeout(ctx, threadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.cfg.JikkyoURL.JoinPath("/api/v1/threads", strconv.FormatInt(id, 10)).String(), nil)
	if err != nil {
		return nil, err
	}
	// 1 日分は大きいので、通常の 10 秒ではなく threadTimeout まで待つ
	client := *srv.client
	client.Timeout = 0
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New(res.Status)
	}
	// 途中で切れたら JSON の読み込みが失敗するので、保存しない（次の回にやり直す）
	var thread struct {
		Comments []struct {
			No      int64  `json:"no"`
			Date    string `json:"date"`
			Mail    string `json:"mail"`
			Content string `json:"content"`
		} `json:"comments"`
	}
	if err := json.NewDecoder(res.Body).Decode(&thread); err != nil {
		return nil, err
	}
	out := make([]threadComment, 0, len(thread.Comments))
	for _, c := range thread.Comments {
		at, ok := parseJikkyoTime(c.Date)
		if !ok {
			continue
		}
		out = append(out, threadComment{No: c.No, At: at, Mail: c.Mail, Content: c.Content})
	}
	return out, nil
}

// cleanupComments は EPGStation で消された録画のコメントを消す
func (srv *Server) cleanupComments(ctx context.Context) error {
	entries, err := os.ReadDir(srv.cfg.CommentsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasSuffix(name, ".pending.json") || !strings.HasSuffix(name, ".json") {
			continue
		}
		id, err := strconv.ParseInt(strings.TrimSuffix(name, ".json"), 10, 64)
		if err != nil {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.cfg.EPGStationURL.JoinPath("/api/recorded", strconv.FormatInt(id, 10)).String(), nil)
		if err != nil {
			return err
		}
		res, err := srv.client.Do(req)
		if err != nil {
			return err
		}
		res.Body.Close()
		if res.StatusCode == http.StatusNotFound {
			srv.forgetRecorded(id)
		}
	}
	return nil
}

// recordedComments は録画の実況コメント。status は saved（保存済み）・pending（録画が終わったら保存する）・none（ない）
func (srv *Server) recordedComments(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || srv.cfg.CommentsDir == "" {
		writeJSON(w, http.StatusOK, map[string]any{"status": "none"})
		return
	}
	var saved savedComments
	if err := readJSONFile(srv.commentsPath(id, false), &saved); err == nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "saved", "jikkyoName": saved.JikkyoName, "comments": saved.Comments})
		return
	}
	var p pendingComments
	if err := readJSONFile(srv.commentsPath(id, true), &p); err == nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "pending", "jikkyoName": p.JikkyoName})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "none"})
}
