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
	// tuned はチューナーが選局している物理チャンネル（放送波とチャンネル）。同じ物理チャンネルならチューナーを増やさずに受信できる
	tuned []physicalChannel
}

// physicalChannel は Mirakurun の物理チャンネル（GR の 19 など）
type physicalChannel struct {
	Type    string `json:"type"`
	Channel string `json:"channel"`
}

// receiving は ch をいまどれかのチューナーが選局しているか
func (t Tuners) receiving(ch physicalChannel) bool {
	return ch.Channel != "" && slices.Contains(t.tuned, ch)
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
	ch, err := rt.physicalChannel(ctx, channelID)
	if err != nil || ch.Type == "" {
		return t, nil
	}
	t.Type = ch.Type
	t.Total, t.Free = t.For(ch.Type)
	return t, nil
}

// physicalChannels はチャンネルの物理チャンネル（Mirakurun の URL とチャンネル ID → GR の 19 など）。変わらないので覚えておく
var physicalChannels sync.Map

// physicalChannel は channelID の放送波（GR・BS・CS など）と物理チャンネルを Mirakurun に聞く
func (rt Runtime) physicalChannel(ctx context.Context, channelID int64) (physicalChannel, error) {
	key := rt.MirakurunURL + "#" + strconv.FormatInt(channelID, 10)
	if ch, ok := physicalChannels.Load(key); ok {
		return ch.(physicalChannel), nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rt.MirakurunURL+"/api/services/"+strconv.FormatInt(channelID, 10), nil)
	if err != nil {
		return physicalChannel{}, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return physicalChannel{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return physicalChannel{}, fmt.Errorf("Mirakurun: %s", res.Status)
	}
	var service struct {
		Channel physicalChannel `json:"channel"`
	}
	if err := json.NewDecoder(res.Body).Decode(&service); err != nil {
		return physicalChannel{}, err
	}
	if service.Channel.Type != "" {
		physicalChannels.Store(key, service.Channel)
	}
	return service.Channel, nil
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

// parseTuners は Mirakurun の GET /api/tuners を読む。
// 放送中の番組のサムネイルを取るだけの受信（SnapshotAgent）は、見る人が来たらすぐやめるので、使っていないものとして数える。
// 使う人がいなくなったチューナーは、Mirakurun が 3 秒ほど選局したままにするが、だれでもすぐ使えるので空きに数える
func parseTuners(r io.Reader) (Tuners, error) {
	var tuners []struct {
		Types       []string `json:"types"`
		IsFree      bool     `json:"isFree"`
		IsAvailable bool     `json:"isAvailable"`
		Users       []struct {
			Agent         string `json:"agent"`
			StreamSetting struct {
				Channel   physicalChannel `json:"channel"`
				NetworkID int64           `json:"networkId"`
				ServiceID int64           `json:"serviceId"`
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
		users := 0
		for _, u := range tuner.Users {
			if u.Agent != SnapshotAgent {
				users++
			}
		}
		if tuner.IsFree || (tuner.IsAvailable && users == 0) {
			t.Free++
			t.Groups[i].Free++
		}
		for _, u := range tuner.Users {
			if u.Agent == SnapshotAgent {
				continue
			}
			ss := u.StreamSetting
			if !t.receiving(ss.Channel) && ss.Channel.Channel != "" {
				t.tuned = append(t.tuned, ss.Channel)
			}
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
