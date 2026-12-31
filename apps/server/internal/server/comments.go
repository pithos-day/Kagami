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

	"github.com/pithos-day/kagami/apps/server/internal/atomicfile"
	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// 録画の実況コメントを保存する。
// NX-Jikkyo は番組の履歴を持たない（いま放送中と次の番組だけ）ので、どの実況チャンネルの番組かは
// 録画中に決めて <録画 ID>.pending.json に書いておき、録画が終わったらその時間のコメントを
// <録画 ID>.json に保存する。どちらも server のデータの下に置く（EPGStation の録画には触らない）

const (
	commentsInterval = time.Minute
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

// savedComment は保存するコメント（投稿時刻はミリ秒）。
// No・UserID・Premium はコメントリストに出すもので、これらを足す前に保存したファイルにはない
type savedComment struct {
	No      int64  `json:"no,omitempty"`
	At      int64  `json:"at"`
	Mail    string `json:"mail,omitempty"`
	Text    string `json:"text"`
	UserID  string `json:"userId,omitempty"`
	Premium bool   `json:"premium,omitempty"`
	// Anonymity は 184（匿名）でコメントしたか
	Anonymity bool `json:"anonymity,omitempty"`
}

type savedComments struct {
	JikkyoID   string         `json:"jikkyoId"`
	JikkyoName string         `json:"jikkyoName"`
	Comments   []savedComment `json:"comments"`
}

// savedCommentsPath は録画が終わってから保存したコメントのファイル（<録画 ID>.json）
func (srv *Server) savedCommentsPath(id int64) string {
	return filepath.Join(srv.cfg.CommentsDir, strconv.FormatInt(id, 10)+".json")
}

// pendingCommentsPath は録画中に決めた実況チャンネルのファイル（<録画 ID>.pending.json）
func (srv *Server) pendingCommentsPath(id int64) string {
	return filepath.Join(srv.cfg.CommentsDir, strconv.FormatInt(id, 10)+".pending.json")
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
	return atomicfile.Write(name, b)
}

func exists(name string) bool {
	_, err := os.Stat(name)
	return err == nil
}

// KeepRecordingComments は ctx が終わるまで、録画中の番組の実況チャンネルを決め、終わった録画のコメントを保存する
func KeepRecordingComments(ctx context.Context, cfg Config, s *store.Store) {
	if cfg.CommentsDir == "" || cfg.JikkyoURL == nil {
		return
	}
	srv := &Server{cfg: cfg, store: s, client: &http.Client{Timeout: 10 * time.Second}}
	runEvery(ctx, cfg.Logger, commentsInterval, func(warn func(string, error)) {
		warn("録画のコメントを保存できません", srv.stepComments(ctx, time.Now()))
	})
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
		if !exists(srv.pendingCommentsPath(r.ID)) && !exists(srv.savedCommentsPath(r.ID)) {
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
		if err := writeJSONFile(srv.pendingCommentsPath(r.ID), p); err != nil {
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
				out.Comments = append(out.Comments, savedComment{No: c.No, At: c.At.UnixMilli(), Mail: c.Mail, Text: c.Content, UserID: c.UserID, Premium: c.Premium, Anonymity: c.Anonymity})
			}
		}
	}
	// スレッドの一覧は新しい順なので、時刻順に並べ直す（再生では時刻順で探す）
	slices.SortStableFunc(out.Comments, func(a, b savedComment) int { return cmp.Compare(a.At, b.At) })
	if err := writeJSONFile(srv.savedCommentsPath(p.RecordedID), out); err != nil {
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
	// UserID はニコニコ実況なら nicolive: で始まる（184 は nicolive:a:…、生 ID は nicolive:<数字>）。
	// NX-Jikkyo で直接投稿されたものは 16 進数のハッシュ
	UserID string
	// Premium はニコニコのプレミアム会員か、Anonymity は 184（匿名）でコメントしたか
	Premium   bool
	Anonymity bool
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
			No        int64  `json:"no"`
			Date      string `json:"date"`
			Mail      string `json:"mail"`
			Content   string `json:"content"`
			UserID    string `json:"user_id"`
			Premium   bool   `json:"premium"`
			Anonymity bool   `json:"anonymity"`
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
		out = append(out, threadComment{No: c.No, At: at, Mail: c.Mail, Content: c.Content, UserID: c.UserID, Premium: c.Premium, Anonymity: c.Anonymity})
	}
	return out, nil
}

// commentRecordedIDs はコメントのファイル（保存済みと録画中に決めたもの）がある録画の ID。
// 消えた録画の片付け（cleanupRecorded）で、store に記録のない録画のコメントも消すために使う
func (srv *Server) commentRecordedIDs() ([]int64, error) {
	if srv.cfg.CommentsDir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(srv.cfg.CommentsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		id, err := strconv.ParseInt(strings.TrimSuffix(name, ".pending"), 10, 64)
		if err != nil {
			continue
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// recordedComments は録画の実況コメント。status は saved（保存済み）・pending（録画が終わったら保存する）・none（ない）
func (srv *Server) recordedComments(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || srv.cfg.CommentsDir == "" {
		writeJSON(w, http.StatusOK, map[string]any{"status": "none"})
		return
	}
	var saved savedComments
	if err := readJSONFile(srv.savedCommentsPath(id), &saved); err == nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "saved", "jikkyoName": saved.JikkyoName, "comments": saved.Comments})
		return
	}
	var p pendingComments
	if err := readJSONFile(srv.pendingCommentsPath(id), &p); err == nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "pending", "jikkyoName": p.JikkyoName})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "none"})
}
