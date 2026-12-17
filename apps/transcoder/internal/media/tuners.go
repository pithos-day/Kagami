package media

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Tuners は Mirakurun のチューナーの数と、そのうち空いている数、チューナーが受信しているチャンネル
type Tuners struct {
	// Total と Free は全部のチューナーの数と空き。チャンネルを指定して聞いたとき（Type がある）は、
	// その放送波を受信できるチューナーだけの数と空き
	Total int `json:"total"`
	Free  int `json:"free"`
	// Channels はいまチューナーが受信しているチャンネル（EPGStation のチャンネル ID）
	Channels []int64 `json:"channels"`
	// Groups は受信できる放送波（GR・BS・CS など）の組み合わせごとの数と空き。
	// 地上波のチューナーが空いていても BS は見られないので、足りるかはこれで数える
	Groups []TunerGroup `json:"groups"`
	// Type はチャンネルを指定して聞いたときの、そのチャンネルの放送波
	Type string `json:"type,omitempty"`
}

// TunerGroup は同じ放送波を受信できるチューナーの集まり
type TunerGroup struct {
	// Types は受信できる放送波（Mirakurun の types。BS と CS を両方受信できるチューナーなら ["BS","CS"]）。
	// 空なら分からないので、どの放送波も受信できるものとして数える
	Types []string `json:"types"`
	Total int      `json:"total"`
	Free  int      `json:"free"`
}

// For は typ の放送波を受信できるチューナーの数と空き。typ が空なら全部のチューナー
func (t Tuners) For(typ string) (total, free int) {
	if typ == "" {
		return t.Total, t.Free
	}
	for _, g := range t.Groups {
		if len(g.Types) == 0 || slices.Contains(g.Types, typ) {
			total += g.Total
			free += g.Free
		}
	}
	return total, free
}

// Tuners は Mirakurun にチューナーの状態を問い合わせる
func (rt Runtime) Tuners(ctx context.Context) (Tuners, error) {
	var t Tuners
	err := rt.getTuners(ctx, func(body io.Reader) (err error) {
		t, err = parseTuners(body)
		return err
	})
	if err != nil {
		return Tuners{}, err
	}
	return t, nil
}

// TunersFor は channelID を受信できるチューナーだけを数えた状態（Total・Free がその放送波のもの）。
// channelID が 0 か、放送波が分からなければ、全部のチューナーを数える
func (rt Runtime) TunersFor(ctx context.Context, channelID int64) (Tuners, error) {
	t, err := rt.Tuners(ctx)
	if err != nil || channelID <= 0 {
		return t, err
	}
	typ, err := rt.channelType(ctx, channelID)
	if err != nil || typ == "" {
		return t, nil
	}
	t.Type = typ
	t.Total, t.Free = t.For(typ)
	return t, nil
}

// channelTypes はチャンネルの放送波（Mirakurun の URL とチャンネル ID → GR など）。放送波は変わらないので覚えておく
var channelTypes sync.Map

// channelType は channelID の放送波（GR・BS・CS など）を Mirakurun に聞く
func (rt Runtime) channelType(ctx context.Context, channelID int64) (string, error) {
	key := rt.MirakurunURL + "#" + strconv.FormatInt(channelID, 10)
	if typ, ok := channelTypes.Load(key); ok {
		return typ.(string), nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rt.MirakurunURL+"/api/services/"+strconv.FormatInt(channelID, 10), nil)
	if err != nil {
		return "", err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Mirakurun: %s", res.Status)
	}
	var service struct {
		Channel struct {
			Type string `json:"type"`
		} `json:"channel"`
	}
	if err := json.NewDecoder(res.Body).Decode(&service); err != nil {
		return "", err
	}
	if service.Channel.Type != "" {
		channelTypes.Store(key, service.Channel.Type)
	}
	return service.Channel.Type, nil
}

// getTuners は Mirakurun の GET /api/tuners の本文を decode に渡す
func (rt Runtime) getTuners(ctx context.Context, decode func(io.Reader) error) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rt.MirakurunURL+"/api/tuners", nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("Mirakurun: %s", res.Status)
	}
	return decode(res.Body)
}

// parseTuners は Mirakurun の GET /api/tuners を読む
func parseTuners(r io.Reader) (Tuners, error) {
	var tuners []struct {
		Types  []string `json:"types"`
		IsFree bool     `json:"isFree"`
		Users  []struct {
			StreamSetting struct {
				NetworkID int64 `json:"networkId"`
				ServiceID int64 `json:"serviceId"`
			} `json:"streamSetting"`
		} `json:"users"`
	}
	if err := json.NewDecoder(r).Decode(&tuners); err != nil {
		return Tuners{}, err
	}
	t := Tuners{Total: len(tuners), Channels: []int64{}, Groups: []TunerGroup{}}
	seen := map[int64]bool{}
	groups := map[string]int{}
	for _, tuner := range tuners {
		types := append([]string{}, tuner.Types...)
		slices.Sort(types)
		key := strings.Join(types, ",")
		i, ok := groups[key]
		if !ok {
			i = len(t.Groups)
			groups[key] = i
			t.Groups = append(t.Groups, TunerGroup{Types: types})
		}
		t.Groups[i].Total++
		if tuner.IsFree {
			t.Free++
			t.Groups[i].Free++
		}
		for _, u := range tuner.Users {
			ss := u.StreamSetting
			if ss.ServiceID == 0 {
				continue // サービスを選ばない受信（チャンネル全体）
			}
			// EPGStation のチャンネル ID は Mirakurun のサービス ID と同じ（networkId * 100000 + serviceId）
			id := ss.NetworkID*100000 + ss.ServiceID
			if !seen[id] {
				seen[id] = true
				t.Channels = append(t.Channels, id)
			}
		}
	}
	return t, nil
}

// TunersBusy は channelID を受信できるチューナーに空きがないとき true。分からないときも true（流しておく再生を譲らせる側に倒す）
func (rt Runtime) TunersBusy(logger *slog.Logger, channelID int64) bool {
	t, err := rt.TunersFor(context.Background(), channelID)
	if err != nil {
		logger.Warn("チューナーの状態を取得できません", "err", err)
		return true
	}
	return t.Free == 0
}

// ServiceUsage は Mirakurun の /api/tuners で、開いているストリームのようす
type ServiceUsage struct {
	// Drops は Mirakurun が誤りの印（TEI）が付いていて捨てたパケットの数
	Drops int64
	// Tuner は受信しているチューナーの名前（tuner-signal の名前と突き合わせる）
	Tuner string
}

// ServiceUsage は channelID のスクランブルを解除しないストリーム（アンテナの調整で開くもの）の、捨てたパケットの数とチューナーを返す
func (rt Runtime) ServiceUsage(ctx context.Context, channelID int64) (ServiceUsage, bool) {
	var usage ServiceUsage
	var ok bool
	err := rt.getTuners(ctx, func(body io.Reader) error {
		usage, ok = parseServiceUsage(body, servicePath(channelID, false))
		return nil
	})
	if err != nil || !ok {
		return ServiceUsage{}, false
	}
	return usage, true
}

// servicePath は Mirakurun のサービスのストリームのパス。
// ServiceUsage は /api/tuners の users[].url とこれを完全一致で突き合わせるので、書式はここでだけ決める
func servicePath(channelID int64, decode bool) string {
	d := "0"
	if decode {
		d = "1"
	}
	return "/api/services/" + strconv.FormatInt(channelID, 10) + "/stream?decode=" + d
}

func parseServiceUsage(r io.Reader, url string) (ServiceUsage, bool) {
	var tuners []struct {
		Name  string `json:"name"`
		Users []struct {
			URL        string `json:"url"`
			StreamInfo map[string]struct {
				Drop int64 `json:"drop"`
			} `json:"streamInfo"`
		} `json:"users"`
	}
	if err := json.NewDecoder(r).Decode(&tuners); err != nil {
		return ServiceUsage{}, false
	}
	for _, t := range tuners {
		for _, u := range t.Users {
			if u.URL != url {
				continue
			}
			usage := ServiceUsage{Tuner: t.Name}
			for _, s := range u.StreamInfo {
				usage.Drops += s.Drop
			}
			return usage, true
		}
	}
	return ServiceUsage{}, false
}
