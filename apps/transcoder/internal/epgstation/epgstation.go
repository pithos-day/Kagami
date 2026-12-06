// Package epgstation は録画の再生（media）とエンコード（archive）の両方で使う、EPGStation の API の呼び出し
package epgstation

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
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
