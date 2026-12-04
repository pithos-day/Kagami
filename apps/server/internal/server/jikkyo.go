package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// NX-Jikkyo の番組情報はこの間だけ使い回す（番組の切り替わりに遅れすぎない長さ）
const jikkyoCacheTTL = 30 * time.Second

// jikkyoProgram は NX-Jikkyo の番組情報（ISO 8601 の時刻のまま返す）
type jikkyoProgram struct {
	Title   string `json:"title"`
	StartAt string `json:"start_at"`
	EndAt   string `json:"end_at"`
}

// jikkyoChannel は実況チャンネルと、その局でいま放送中・次に放送する番組、いまの勢い
type jikkyoChannel struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Present   *jikkyoProgram `json:"program_present"`
	Following *jikkyoProgram `json:"program_following"`
	// 1 分あたりのコメント数。実況中のスレッドがなければ null
	Force *int `json:"force"`
}

// nxJikkyoChannel は NX-Jikkyo の /api/v1/channels の 1 件。勢いは実況中のスレッドから読む
type nxJikkyoChannel struct {
	jikkyoChannel
	Threads []struct {
		Status string `json:"status"`
		Force  *int   `json:"jikkyo_force"`
	} `json:"threads"`
}

type jikkyoCache struct {
	mu       sync.Mutex
	at       time.Time
	channels []jikkyoChannel
}

// jikkyoChannels は NX-Jikkyo の実況チャンネルと放送中の番組を返す。
// NX-Jikkyo の API は CORS でブラウザから読めないので、ここで取り次ぐ。
// スレッドの一覧は大きいので、実況中のスレッドの勢いだけを残して落とす
func (srv *Server) jikkyoChannels(w http.ResponseWriter, r *http.Request) {
	channels, err := srv.fetchJikkyoChannels(r.Context())
	if err != nil {
		srv.cfg.Logger.Warn("NX-Jikkyo の番組情報を取得できません", "err", err)
		writeError(w, http.StatusBadGateway, "NX-Jikkyo に接続できません")
		return
	}
	writeJSON(w, http.StatusOK, channels)
}

func (srv *Server) fetchJikkyoChannels(ctx context.Context) ([]jikkyoChannel, error) {
	c := &srv.jikkyo
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.at.IsZero() && time.Since(c.at) < jikkyoCacheTTL {
		return c.channels, nil
	}
	// ログインのクッキーなどは送らず、Kagami から新しく取りに行く
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.cfg.JikkyoURL.JoinPath("/api/v1/channels").String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	res, err := srv.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("NX-Jikkyo が %d を返しました", res.StatusCode)
	}
	var raw []nxJikkyoChannel
	if err := json.NewDecoder(res.Body).Decode(&raw); err != nil {
		return nil, err
	}
	channels := make([]jikkyoChannel, len(raw))
	for i, ch := range raw {
		channels[i] = ch.jikkyoChannel
		for _, th := range ch.Threads {
			if th.Status == "ACTIVE" {
				channels[i].Force = th.Force
			}
		}
	}
	c.at = time.Now()
	c.channels = channels
	return channels, nil
}
