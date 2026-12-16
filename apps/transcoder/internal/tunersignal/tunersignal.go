// Package tunersignal は tuner-signal（別のリポジトリ pithos-day/tuner-signal）から、チューナーの C/N を読む
package tunersignal

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

// stale より前に読んだ値は使わない
const stale = 5 * time.Second

type reading struct {
	Name      string   `json:"name"`
	Locked    bool     `json:"locked"`
	CN        *float64 `json:"cn"`
	UpdatedAt int64    `json:"updatedAt"`
	Error     string   `json:"error"`
}

type Client struct {
	url  string
	http *http.Client
	now  func() time.Time
}

// New は url（例: http://tuner-signal:8084）の tuner-signal を読む
func New(url string) *Client {
	return &Client{url: url, http: &http.Client{Timeout: 5 * time.Second}, now: time.Now}
}

// CN は tuner（Mirakurun の /api/tuners の name）の C/N（dB）を返す。ロックしていない、古い、読めないときは false
func (c *Client) CN(ctx context.Context, tuner string) (float64, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url+"/signal", nil)
	if err != nil {
		return 0, false
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0, false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 0, false
	}
	return pick(res.Body, tuner, c.now())
}

func pick(r io.Reader, tuner string, now time.Time) (float64, bool) {
	var body struct {
		Tuners []reading `json:"tuners"`
	}
	if err := json.NewDecoder(r).Decode(&body); err != nil {
		return 0, false
	}
	for _, t := range body.Tuners {
		if t.Name != tuner {
			continue
		}
		if t.Error != "" || !t.Locked || t.CN == nil || now.Sub(time.UnixMilli(t.UpdatedAt)) > stale {
			return 0, false
		}
		return *t.CN, true
	}
	return 0, false
}
