// Package encoding は H.264 の変換設定。管理者がアプリ設定で変え、server が保存する。
// transcoder は起動したときに server から読み、次に起動するまで同じ設定で変換する
// （同じチャンネルのライブを共有したり、巻き戻し用に残したセグメントをつないだりするので、途中で変えない）。
//
// 再生（ライブと録画の HLS）と保存用の mp4 は、プロファイルとインターレース解除を共通にする。
// 再生はビットレート、保存用の mp4 は品質（CRF）で量を決める。GOP やセグメント長、画素形式、音声の形式は HLS の作りに関わるので変えさせない。
package encoding

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"
)

type Settings struct {
	// H.264 のプロファイル（high / main）
	Profile string `json:"profile"`
	// インターレース解除（yadif / bwdif / none）。GPU（VAAPI）では none 以外は deinterlace_vaapi にする
	Deinterlace string  `json:"deinterlace"`
	Live        Live    `json:"live"`
	Archive     Archive `json:"archive"`
}

// Live はライブと録画の再生（HLS）
type Live struct {
	// libx264 のプリセット。GPU（VAAPI）では使わない
	Preset    string    `json:"preset"`
	Qualities []Quality `json:"qualities"`
}

// Quality は画質ごとのビットレート。画質の名前と解像度は変えない
type Quality struct {
	Name         string `json:"name"`
	VideoBitrate int    `json:"videoBitrateKbps"`
	AudioBitrate int    `json:"audioBitrateKbps"`
}

// Archive は録画の保存用の mp4（いつも libx264 で、解像度はそのまま）
type Archive struct {
	Preset       string `json:"preset"`
	CRF          int    `json:"crf"`
	AudioBitrate int    `json:"audioBitrateKbps"`
	// 副音声だけの m4a
	SubAudioBitrate int `json:"subAudioBitrateKbps"`
}

var (
	Profiles     = []string{"high", "main"}
	Deinterlaces = []string{"yadif", "bwdif", "none"}
	Presets      = []string{"ultrafast", "superfast", "veryfast", "faster", "fast", "medium", "slow", "slower", "veryslow"}
)

const (
	minVideoBitrate = 100
	maxVideoBitrate = 50000
	minAudioBitrate = 32
	maxAudioBitrate = 512
	minCRF          = 1
	maxCRF          = 51
)

// Defaults は設定を変えていないときの値（設定を入れる前に固定していた値）
func Defaults() Settings {
	return Settings{
		Profile:     "high",
		Deinterlace: "yadif",
		Live: Live{
			Preset: "veryfast",
			Qualities: []Quality{
				{Name: "1080p", VideoBitrate: 6000, AudioBitrate: 192},
				{Name: "720p", VideoBitrate: 3000, AudioBitrate: 192},
				{Name: "480p", VideoBitrate: 1200, AudioBitrate: 128},
			},
		},
		Archive: Archive{Preset: "medium", CRF: 23, AudioBitrate: 192, SubAudioBitrate: 128},
	}
}

// Normalize は正しくない値を項目ごとに既定の値にし、直した項目を返す。
// 1 つの値の間違いで全部の変換が止まらないよう、読んだ設定はこれを通してから使う
func Normalize(s Settings) (Settings, []string) {
	d := Defaults()
	var fixed []string
	pick := func(name string, v *string, allowed []string, def string) {
		if !slices.Contains(allowed, *v) {
			fixed = append(fixed, name)
			*v = def
		}
	}
	within := func(name string, v *int, lo, hi, def int) {
		if *v < lo || *v > hi {
			fixed = append(fixed, name)
			*v = def
		}
	}
	pick("profile", &s.Profile, Profiles, d.Profile)
	pick("deinterlace", &s.Deinterlace, Deinterlaces, d.Deinterlace)
	pick("live.preset", &s.Live.Preset, Presets, d.Live.Preset)
	// 画質は既定と同じ名前・順番にする。ないもの・知らないものは既定の値を使う
	qualities := make([]Quality, len(d.Live.Qualities))
	for i, def := range d.Live.Qualities {
		q := def
		j := slices.IndexFunc(s.Live.Qualities, func(q Quality) bool { return q.Name == def.Name })
		if j < 0 {
			fixed = append(fixed, "live.qualities."+def.Name)
		} else {
			q = s.Live.Qualities[j]
			within("live.qualities."+def.Name+".videoBitrateKbps", &q.VideoBitrate, minVideoBitrate, maxVideoBitrate, def.VideoBitrate)
			within("live.qualities."+def.Name+".audioBitrateKbps", &q.AudioBitrate, minAudioBitrate, maxAudioBitrate, def.AudioBitrate)
		}
		qualities[i] = q
	}
	s.Live.Qualities = qualities
	pick("archive.preset", &s.Archive.Preset, Presets, d.Archive.Preset)
	within("archive.crf", &s.Archive.CRF, minCRF, maxCRF, d.Archive.CRF)
	within("archive.audioBitrateKbps", &s.Archive.AudioBitrate, minAudioBitrate, maxAudioBitrate, d.Archive.AudioBitrate)
	within("archive.subAudioBitrateKbps", &s.Archive.SubAudioBitrate, minAudioBitrate, maxAudioBitrate, d.Archive.SubAudioBitrate)
	return s, fixed
}

// Quality は画質 name のビットレート。なければ false
func (s Settings) Quality(name string) (Quality, bool) {
	i := slices.IndexFunc(s.Live.Qualities, func(q Quality) bool { return q.Name == name })
	if i < 0 {
		return Quality{}, false
	}
	return s.Live.Qualities[i], true
}

// Loaded は起動したときに読んだ設定と、読めなかったときの理由
type Loaded struct {
	Settings Settings `json:"settings"`
	// server から読めずに既定の値で動いているとき、その理由
	Error string `json:"error,omitempty"`
	// 正しくなかったので既定の値にした項目
	Fixed []string `json:"fixed,omitempty"`
}

const (
	fetchAttempts = 30
	fetchInterval = time.Second
)

// Fetch は server（serverURL の /internal/encoding）から設定を読む。
// compose では server と同時に起動するので、しばらく読み直す。読めなければ既定の値にして、理由を残す
func Fetch(ctx context.Context, serverURL string, logger *slog.Logger) Loaded {
	if serverURL == "" {
		return Loaded{Settings: Defaults(), Error: "SERVER_URL が設定されていないので、既定の値で変換します"}
	}
	var err error
retry:
	for i := range fetchAttempts {
		var s Settings
		if s, err = fetch(ctx, serverURL+"/internal/encoding"); err == nil {
			normalized, fixed := Normalize(s)
			if len(fixed) > 0 {
				logger.Warn("エンコード設定の一部が正しくないので、既定の値にしました", "fields", fixed)
			}
			return Loaded{Settings: normalized, Fixed: fixed}
		}
		if i == fetchAttempts-1 {
			break
		}
		select {
		case <-ctx.Done():
			break retry
		case <-time.After(fetchInterval):
		}
	}
	logger.Warn("server からエンコード設定を読めないので、既定の値で変換します", "err", err)
	return Loaded{Settings: Defaults(), Error: "server からエンコード設定を読めないので、既定の値で変換しています: " + err.Error()}
}

func fetch(ctx context.Context, url string) (Settings, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Settings{}, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return Settings{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return Settings{}, fmt.Errorf("server: %s", res.Status)
	}
	var s Settings
	if err := json.NewDecoder(res.Body).Decode(&s); err != nil {
		return Settings{}, err
	}
	return s, nil
}
