// Package epgstation は録画の再生（media）とエンコード（archive）の両方で使う、EPGStation の API の呼び出し
package epgstation

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// VideoDuration は録画ファイル（videoURL は /api/videos/{id}）の長さ（秒）を返す
func VideoDuration(ctx context.Context, videoURL string) (float64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, videoURL+"/duration", nil)
	if err != nil {
		return 0, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("EPGStation に接続できません: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("録画の長さを取得できません（%d）", res.StatusCode)
	}
	var body struct {
		Duration float64 `json:"duration"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return 0, fmt.Errorf("録画の長さを読めません: %w", err)
	}
	return body.Duration, nil
}

// Programs は channelID のチャンネルの、startAt から days 日分の番組の放送時間（[始まり, 終わり] の Unix ミリ秒）
func Programs(ctx context.Context, baseURL string, channelID int64, startAt time.Time, days int) ([][2]int64, error) {
	u := fmt.Sprintf("%s/api/schedules/%d?startAt=%d&days=%d&isHalfWidth=true", baseURL, channelID, startAt.UnixMilli(), days)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("EPGStation に接続できません: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("番組表を取得できません（%d）", res.StatusCode)
	}
	var body []struct {
		Programs []struct {
			StartAt int64 `json:"startAt"`
			EndAt   int64 `json:"endAt"`
		} `json:"programs"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("番組表を読めません: %w", err)
	}
	var out [][2]int64
	for _, c := range body {
		for _, p := range c.Programs {
			if p.EndAt > p.StartAt {
				out = append(out, [2]int64{p.StartAt, p.EndAt})
			}
		}
	}
	return out, nil
}
