package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// 実況コメントのリストに出す、ニコニコのユーザー名とアイコン。
// 引けるのは生 ID（nicolive:<数字>）でコメントした人だけ。184 や NX-Jikkyo のコメントは引けない。
// ニコニコの API は 1 人ずつしか引けないので、引いたものはしばらく使い回して、見ている人みんなで共有する

const (
	// 名前やアイコンはめったに変わらないので長く使い回す（引けなかった人も同じ）
	nicoUserTTL = 24 * time.Hour
	// 失敗したとき（ニコニコが止まっているなど）は、少し待ってから引き直す
	nicoUserRetry = 5 * time.Minute
	// 一度に引くのは画面に見えている人くらいまで
	maxNicoUsers = 50
	// ニコニコに同時に問い合わせる数
	nicoUserParallel = 4
	nicoUserTimeout  = 10 * time.Second
	// 使われなくなったものを消すまでの数の目安
	maxNicoUserCache = 20000
)

var nicoUserIDPattern = regexp.MustCompile(`^[0-9]{1,12}$`)

type nicoUser struct {
	Name string `json:"name"`
	Icon string `json:"icon,omitempty"`
}

type nicoUserEntry struct {
	at   time.Time
	ttl  time.Duration
	user *nicoUser // 引けなかった人は nil
}

type nicoUserCache struct {
	mu      sync.Mutex
	entries map[string]nicoUserEntry
}

func (c *nicoUserCache) get(id string, now time.Time) (nicoUserEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[id]
	if !ok || now.Sub(e.at) >= e.ttl {
		return nicoUserEntry{}, false
	}
	return e, true
}

func (c *nicoUserCache) put(id string, e nicoUserEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]nicoUserEntry{}
	}
	// 増えすぎたら古いものを消す
	if len(c.entries) >= maxNicoUserCache {
		for k, v := range c.entries {
			if e.at.Sub(v.at) >= v.ttl {
				delete(c.entries, k)
			}
		}
	}
	if len(c.entries) >= maxNicoUserCache {
		clear(c.entries)
	}
	c.entries[id] = e
}

// fetchNicoUser はニコニコのユーザーを 1 人引く。いないユーザー（退会など）は nil を返す
func (srv *Server) fetchNicoUser(ctx context.Context, id string) (*nicoUser, error) {
	ctx, cancel := context.WithTimeout(ctx, nicoUserTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.cfg.NicoAPIURL.JoinPath("/v1/users", id).String(), nil)
	if err != nil {
		return nil, err
	}
	// ニコニコの API はどの画面からの問い合わせかを付けないと断られる
	req.Header.Set("X-Frontend-Id", "6")
	req.Header.Set("X-Frontend-Version", "0")
	res, err := srv.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ユーザー %s: %s", id, res.Status)
	}
	var body struct {
		Data struct {
			User struct {
				Nickname string `json:"nickname"`
				Icons    struct {
					Small string `json:"small"`
				} `json:"icons"`
			} `json:"user"`
		} `json:"data"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, err
	}
	u := body.Data.User
	if u.Nickname == "" {
		return nil, nil
	}
	icon := u.Icons.Small
	// 画像は https のものだけ使う（画面から直接読む）
	if !strings.HasPrefix(icon, "https://") {
		icon = ""
	}
	return &nicoUser{Name: u.Nickname, Icon: icon}, nil
}

// nicoUsers は ids のユーザーを引く（使い回せるものは使い回す）。引けたユーザーだけを返す
func (srv *Server) nicoUsers(ctx context.Context, ids []string, now time.Time) map[string]nicoUser {
	out := map[string]nicoUser{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, nicoUserParallel)
	for _, id := range ids {
		if e, ok := srv.nicoCache.get(id, now); ok {
			if e.user != nil {
				out[id] = *e.user
			}
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			user, err := srv.fetchNicoUser(ctx, id)
			if err != nil {
				srv.cfg.Logger.Debug("ニコニコのユーザーを引けません", "id", id, "err", err)
				srv.nicoCache.put(id, nicoUserEntry{at: now, ttl: nicoUserRetry})
				return
			}
			srv.nicoCache.put(id, nicoUserEntry{at: now, ttl: nicoUserTTL, user: user})
			if user != nil {
				mu.Lock()
				out[id] = *user
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return out
}

// jikkyoUsers は GET /api/kagami/jikkyo/users?ids=1,2,3（ニコニコのユーザー ID、数字だけ）。
// 返すのは引けたユーザーだけ（{"users": {"<ID>": {"name", "icon"}}}）
func (srv *Server) jikkyoUsers(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("ids")
	if raw == "" {
		writeJSON(w, http.StatusOK, map[string]any{"users": map[string]nicoUser{}})
		return
	}
	seen := map[string]bool{}
	var ids []string
	for _, id := range strings.Split(raw, ",") {
		if !nicoUserIDPattern.MatchString(id) {
			writeError(w, http.StatusBadRequest, "ユーザー ID は数字で指定してください")
			return
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) > maxNicoUsers {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("一度に引けるのは %d 人までです", maxNicoUsers))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": srv.nicoUsers(r.Context(), ids, time.Now())})
}
