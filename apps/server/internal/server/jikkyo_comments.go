package server

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"time"
)

// ライブ視聴で巻き戻したところの実況コメント。WebSocket で受け取れるのは見始めてからの分だけなので、
// それより前は NX-Jikkyo のスレッド（1 日分、放送中のスレッドもいままでの分が取れる）から集める。
// スレッドは数 MB〜数十 MB あるので、取ったものはしばらく使い回して、見ている人みんなで共有する

const (
	// 放送中のスレッドは伸びていくので、この間だけ使い回す
	activeThreadTTL = 30 * time.Second
	// 終わったスレッドは変わらないので長く使い回す。使われなくなったら消す
	endedThreadTTL = 10 * time.Minute
	// 一度に返すのは番組 1 本分程度まで
	maxCommentsRange = 12 * time.Hour
)

var jikkyoIDPattern = regexp.MustCompile(`^jk[0-9]+$`)

type threadCache struct {
	mu sync.Mutex
	// チャンネルごとのスレッドの一覧
	lists map[string]*cachedThreads
	// スレッドごとのコメント
	threads map[int64]*cachedComments
}

type cachedThreads struct {
	mu      sync.Mutex
	at      time.Time
	threads []jikkyoThread
}

type cachedComments struct {
	mu       sync.Mutex
	at       time.Time
	ttl      time.Duration
	used     time.Time
	comments []threadComment
}

func (c *threadCache) list(id string) *cachedThreads {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lists == nil {
		c.lists = map[string]*cachedThreads{}
	}
	if c.lists[id] == nil {
		c.lists[id] = &cachedThreads{}
	}
	return c.lists[id]
}

// thread はスレッドのコメントの入れ物。しばらく使われていないものは、ついでに消す
func (c *threadCache) thread(id int64, now time.Time) *cachedComments {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.threads == nil {
		c.threads = map[int64]*cachedComments{}
	}
	for k, t := range c.threads {
		if k != id && t.mu.TryLock() {
			if now.Sub(t.used) > endedThreadTTL {
				delete(c.threads, k)
			}
			t.mu.Unlock()
		}
	}
	if c.threads[id] == nil {
		c.threads[id] = &cachedComments{}
	}
	return c.threads[id]
}

func (srv *Server) jikkyoThreads(ctx context.Context, id string, now time.Time) ([]jikkyoThread, error) {
	l := srv.threads.list(id)
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.at.IsZero() && now.Sub(l.at) < activeThreadTTL {
		return l.threads, nil
	}
	var threads []jikkyoThread
	if err := srv.getJSON(ctx, srv.cfg.JikkyoURL.JoinPath("/api/v1/channels", id, "threads"), &threads); err != nil {
		return nil, fmt.Errorf("スレッドの一覧: %w", err)
	}
	l.at, l.threads = now, threads
	return threads, nil
}

func (srv *Server) cachedThreadComments(ctx context.Context, id int64, ended bool, now time.Time) ([]threadComment, error) {
	t := srv.threads.thread(id, now)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.used = now
	if !t.at.IsZero() && now.Sub(t.at) < t.ttl {
		return t.comments, nil
	}
	comments, err := srv.threadComments(ctx, id)
	if err != nil {
		return nil, err
	}
	t.at, t.comments = now, comments
	t.ttl = activeThreadTTL
	if ended {
		t.ttl = endedThreadTTL
	}
	return comments, nil
}

type liveComment struct {
	// Thread と No は、WebSocket で受け取ったコメントと重ならないようにするためのキー
	Thread int64  `json:"thread"`
	No     int64  `json:"no"`
	At     int64  `json:"at"`
	Mail   string `json:"mail,omitempty"`
	Text   string `json:"text"`
	// UserID と Premium はコメントリストに出す（threadComment を参照）
	UserID    string `json:"userId,omitempty"`
	Premium   bool   `json:"premium,omitempty"`
	Anonymity bool   `json:"anonymity,omitempty"`
}

// collectComments は実況チャンネル id で from〜to（ミリ秒）に投稿されたコメントを時刻順に集める
func (srv *Server) collectComments(ctx context.Context, id string, from, to time.Time, now time.Time) ([]liveComment, error) {
	threads, err := srv.jikkyoThreads(ctx, id, now)
	if err != nil {
		return nil, err
	}
	out := []liveComment{}
	// スレッドの一覧は新しい順なので、古い順に読んで時刻順にする
	for i := len(threads) - 1; i >= 0; i-- {
		th := threads[i]
		start, ok1 := parseJikkyoTime(th.StartAt)
		end, ok2 := parseJikkyoTime(th.EndAt)
		if !ok1 || !ok2 || !start.Before(to) || !end.After(from) || start.After(now) {
			continue
		}
		comments, err := srv.cachedThreadComments(ctx, th.ID, !end.After(now), now)
		if err != nil {
			return nil, fmt.Errorf("スレッド %d: %w", th.ID, err)
		}
		for _, c := range comments {
			if !c.At.Before(from) && c.At.Before(to) && c.Content != "" {
				out = append(out, liveComment{Thread: th.ID, No: c.No, At: c.At.UnixMilli(), Mail: c.Mail, Text: c.Content, UserID: c.UserID, Premium: c.Premium, Anonymity: c.Anonymity})
			}
		}
	}
	return out, nil
}

// jikkyoComments は GET /api/kagami/jikkyo/{id}/comments?from=&to=（ミリ秒）。
// NX-Jikkyo の API は CORS でブラウザから読めず、スレッドも大きいので、ここで範囲を絞って返す
func (srv *Server) jikkyoComments(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	from, err1 := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
	to, err2 := strconv.ParseInt(r.URL.Query().Get("to"), 10, 64)
	if !jikkyoIDPattern.MatchString(id) || err1 != nil || err2 != nil || from >= to {
		writeError(w, http.StatusBadRequest, "実況チャンネルか時刻の指定が正しくありません")
		return
	}
	if time.Duration(to-from)*time.Millisecond > maxCommentsRange {
		writeError(w, http.StatusBadRequest, "一度に取れるのは 12 時間分までです")
		return
	}
	comments, err := srv.collectComments(r.Context(), id, time.UnixMilli(from), time.UnixMilli(to), time.Now())
	if err != nil {
		srv.cfg.Logger.Warn("実況コメントを取得できません", "jikkyo", id, "err", err)
		writeError(w, http.StatusBadGateway, "NX-Jikkyo からコメントを取得できません")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"comments": comments})
}
