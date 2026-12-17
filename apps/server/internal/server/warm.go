package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// トップページの再生をだれも開いていないときも流しておくか
const (
	// WarmAuto はチューナーが 2 本以上あるときだけ流す。1 本だと番組表の取得（Mirakurun の優先度 -1）を止めてしまうため
	WarmAuto = "auto"
	WarmOn   = "on"
	WarmOff  = "off"
)

const (
	warmInterval = 5 * time.Second
	// 止められた（視聴者にチューナーを譲った）か失敗したら、しばらく待ってから流し直す
	warmRetry = 30 * time.Second
)

// homeKeeper はトップページで流すチャンネルの変換を続けておく。
// ページを開いた人は同じ変換に相乗りするので、変換の準備を待たずに映る
type homeKeeper struct {
	srv  *Server
	mode string
	now  func() time.Time

	session string
	channel int64
	// channelType は流しているチャンネルの放送波（GR など。分からなければ空）
	channelType string
	retryAt     time.Time
}

// KeepHomeWarm は ctx が終わるまでトップページの変換を続ける
func KeepHomeWarm(ctx context.Context, cfg Config, s *store.Store, mode string) {
	if mode == WarmOff {
		return
	}
	k := newHomeKeeper(cfg, s, mode)
	defer k.stop(context.Background())
	t := time.NewTicker(warmInterval)
	defer t.Stop()
	for {
		k.step(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func newHomeKeeper(cfg Config, s *store.Store, mode string) *homeKeeper {
	return &homeKeeper{
		srv:  &Server{cfg: cfg, store: s, client: &http.Client{Timeout: 10 * time.Second}},
		mode: mode,
		now:  time.Now,
	}
}

func (k *homeKeeper) step(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	logger := k.srv.cfg.Logger

	ch, _, err := k.srv.homeChannel(ctx)
	if err != nil {
		logger.Warn("トップページのチャンネルを決められません", "err", err)
		return
	}
	if ch == 0 {
		k.stop(ctx)
		return
	}

	// そのチャンネルを受信できるチューナーだけを数える（地上波が空いていても BS は流せない）
	var tuners struct {
		Total int    `json:"total"`
		Free  int    `json:"free"`
		Type  string `json:"type"`
	}
	u := k.srv.cfg.TranscoderURL.JoinPath("/api/play/tuners")
	u.RawQuery = "channelId=" + strconv.FormatInt(ch, 10)
	if err := k.srv.getJSON(ctx, u, &tuners); err != nil {
		logger.Warn("チューナーの状態を取得できません", "err", err)
		return
	}
	// 自分のほかに 1 本は空けておく（auto のとき）
	need := 1
	if k.mode == WarmAuto {
		need = 2
	}
	// いま流している変換が使っているチューナーは、同じ放送波なら自分の分として数える
	holding := 0
	if k.session != "" && (k.channelType == "" || tuners.Type == "" || k.channelType == tuners.Type) {
		holding = 1
	}
	if tuners.Total < need || tuners.Free+holding < need {
		k.stop(ctx)
		return
	}
	if k.session != "" && k.channel == ch {
		if err := k.heartbeat(ctx); err != nil {
			logger.Info("トップページの変換が止まりました", "channelId", ch, "err", err)
			k.stop(ctx)
			k.retryAt = k.now().Add(warmRetry)
		}
		return
	}
	if k.now().Before(k.retryAt) {
		return
	}
	k.stop(ctx)
	id, err := k.create(ctx, ch)
	if err != nil {
		logger.Warn("トップページの変換を始められません", "channelId", ch, "err", err)
		k.retryAt = k.now().Add(warmRetry)
		return
	}
	logger.Info("トップページの変換を始めました", "channelId", ch)
	k.session, k.channel, k.channelType = id, ch, tuners.Type
}

func (k *homeKeeper) create(ctx context.Context, ch int64) (string, error) {
	body, _ := json.Marshal(map[string]any{
		// 画面と同じ指定にして、トップページを開いた人が相乗りできるようにする（画質は transcoder の既定）
		"source": map[string]any{"kind": "live", "channelId": ch, "audio": "main", "ambient": true},
	})
	var res struct {
		SessionID string `json:"sessionId"`
	}
	if err := k.post(ctx, "/api/play/sessions", body, http.StatusCreated, &res); err != nil {
		return "", err
	}
	if res.SessionID == "" {
		return "", errors.New("セッション ID がありません")
	}
	return res.SessionID, nil
}

func (k *homeKeeper) heartbeat(ctx context.Context) error {
	var state struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	if err := k.post(ctx, "/api/play/sessions/"+k.session+"/heartbeat", nil, http.StatusOK, &state); err != nil {
		return err
	}
	if state.Status == "error" {
		return errors.New(state.Error)
	}
	return nil
}

func (k *homeKeeper) stop(ctx context.Context) {
	if k.session == "" {
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, k.srv.cfg.TranscoderURL.JoinPath("/api/play/sessions", k.session).String(), nil)
	if err == nil {
		if res, err := k.srv.client.Do(req); err == nil {
			res.Body.Close()
		}
	}
	k.session, k.channel, k.channelType = "", 0, ""
}

func (k *homeKeeper) post(ctx context.Context, path string, body []byte, want int, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, k.srv.cfg.TranscoderURL.JoinPath(path).String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := k.srv.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != want {
		return fmt.Errorf("transcoder: %s", res.Status)
	}
	return json.NewDecoder(res.Body).Decode(v)
}
