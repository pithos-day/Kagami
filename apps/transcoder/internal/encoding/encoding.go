// Package encoding は H.264 の変換設定。管理者がアプリ設定で変え、server が保存する。
// transcoder は起動したときに server から読み、次に起動するまで同じ設定で変換する
// （同じチャンネルのライブを共有したり、巻き戻し用に残したセグメントをつないだりするので、途中で変えない）。
//
// 再生（ライブと録画の HLS）と録画の保存用の mp4 は別々に決める。再生はビットレート、保存用の mp4 は品質（CRF・QP）で量を決める。
// GOP やセグメント長、画素形式、音声の形式は HLS の作りに関わるので変えさせない。
package encoding

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"
)

// エンコーダー。GPU は TRANSCODER_HWACCEL=vaapi のときだけ使える
const (
	VAAPI    = "vaapi"
	Software = "software"
)

type Settings struct {
	Live    Live    `json:"live"`
	Archive Archive `json:"archive"`
	Preview Preview `json:"preview"`
}

// 再生バーの画像の作り方
const (
	// 事前に作っておく（録画は全体のスプライト画像、ライブは変換と一緒に縮小画像）
	Prebuilt = "prebuilt"
	// カーソルを合わせたときに 1 枚ずつ作る
	OnDemand = "ondemand"
)

// Preview は再生バーにカーソルを合わせたときの画像。事前に作ると待たずに出せるが、
// 録画は開いたときにファイルを最後まで読み、ライブは変換しているあいだ縮小画像も作り続ける
type Preview struct {
	Recorded string `json:"recorded"`
	Live     string `json:"live"`
}

// Live はライブと録画の再生（HLS）
type Live struct {
	// vaapi（h264_vaapi）か software（libx264）
	Encoder string `json:"encoder"`
	// H.264 のプロファイル（high / main）
	Profile string `json:"profile"`
	// インターレース解除（yadif / bwdif / none）。GPU では none 以外は deinterlace_vaapi にする
	Deinterlace string `json:"deinterlace"`
	// libx264 のプリセット。GPU では使わない
	Preset    string    `json:"preset"`
	Qualities []Quality `json:"qualities"`
}

// Quality は画質ごとのビットレート。画質の名前と解像度は変えない
type Quality struct {
	Name         string `json:"name"`
	VideoBitrate int    `json:"videoBitrateKbps"`
	AudioBitrate int    `json:"audioBitrateKbps"`
}

// Archive は録画の保存用の mp4（解像度はそのまま）
type Archive struct {
	// software（libx264）か vaapi（h264_vaapi）
	Encoder     string `json:"encoder"`
	Profile     string `json:"profile"`
	Deinterlace string `json:"deinterlace"`
	// libx264 のプリセットと品質。GPU では使わない
	Preset string `json:"preset"`
	CRF    int    `json:"crf"`
	// GPU の品質（固定 QP）。CPU では使わない
	QP           int `json:"qp"`
	AudioBitrate int `json:"audioBitrateKbps"`
	// 副音声だけの m4a
	SubAudioBitrate int `json:"subAudioBitrateKbps"`
}

var (
	Encoders     = []string{VAAPI, Software}
	Profiles     = []string{"high", "main"}
	Deinterlaces = []string{"yadif", "bwdif", "none"}
	Presets      = []string{"ultrafast", "superfast", "veryfast", "faster", "fast", "medium", "slow", "slower", "veryslow"}
	PreviewModes = []string{Prebuilt, OnDemand}
)

const (
	minVideoBitrate = 100
	maxVideoBitrate = 50000
	minAudioBitrate = 32
	maxAudioBitrate = 512
	minQuality      = 1
	maxQuality      = 51
)

// Defaults は設定を変えていないときの値（設定を入れる前に固定していた値）。
// 再生は GPU で、使えなければ CPU で変換する（Resolve）
func Defaults() Settings {
	return Settings{
		Live: Live{
			Encoder:     VAAPI,
			Profile:     "high",
			Deinterlace: "yadif",
			Preset:      "veryfast",
			Qualities: []Quality{
				{Name: "1080p", VideoBitrate: 6000, AudioBitrate: 192},
				{Name: "720p", VideoBitrate: 3000, AudioBitrate: 192},
				{Name: "480p", VideoBitrate: 1200, AudioBitrate: 128},
			},
		},
		Archive: Archive{
			Encoder: Software, Profile: "high", Deinterlace: "yadif",
			Preset: "medium", CRF: 23, QP: 23, AudioBitrate: 192, SubAudioBitrate: 128,
		},
		Preview: Preview{Recorded: Prebuilt, Live: Prebuilt},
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
	pick("live.encoder", &s.Live.Encoder, Encoders, d.Live.Encoder)
	pick("live.profile", &s.Live.Profile, Profiles, d.Live.Profile)
	pick("live.deinterlace", &s.Live.Deinterlace, Deinterlaces, d.Live.Deinterlace)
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
	pick("archive.encoder", &s.Archive.Encoder, Encoders, d.Archive.Encoder)
	pick("archive.profile", &s.Archive.Profile, Profiles, d.Archive.Profile)
	pick("archive.deinterlace", &s.Archive.Deinterlace, Deinterlaces, d.Archive.Deinterlace)
	pick("archive.preset", &s.Archive.Preset, Presets, d.Archive.Preset)
	within("archive.crf", &s.Archive.CRF, minQuality, maxQuality, d.Archive.CRF)
	within("archive.qp", &s.Archive.QP, minQuality, maxQuality, d.Archive.QP)
	within("archive.audioBitrateKbps", &s.Archive.AudioBitrate, minAudioBitrate, maxAudioBitrate, d.Archive.AudioBitrate)
	within("archive.subAudioBitrateKbps", &s.Archive.SubAudioBitrate, minAudioBitrate, maxAudioBitrate, d.Archive.SubAudioBitrate)
	pick("preview.recorded", &s.Preview.Recorded, PreviewModes, d.Preview.Recorded)
	pick("preview.live", &s.Preview.Live, PreviewModes, d.Preview.Live)
	return s, fixed
}

// Resolve は GPU を使えないとき（gpu が false）、GPU を選んだ変換を CPU にする。そうしたものの説明を返す
func Resolve(s Settings, gpu bool) (Settings, []string) {
	if gpu {
		return s, nil
	}
	var notes []string
	if s.Live.Encoder == VAAPI {
		s.Live.Encoder = Software
		notes = append(notes, "GPU を使えないので、再生は CPU（libx264）で変換しています")
	}
	if s.Archive.Encoder == VAAPI {
		s.Archive.Encoder = Software
		notes = append(notes, "GPU を使えないので、保存用の mp4 は CPU（libx264）で変換しています")
	}
	return s, notes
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

// VideoCodecArgs は保存用の映像のエンコーダーの ffmpeg の引数（録画の mp4 とクリップで同じものを使う）
func (s Archive) VideoCodecArgs() []string {
	if s.Encoder == VAAPI {
		return []string{"-c:v", "h264_vaapi", "-profile:v", s.Profile, "-rc_mode", "CQP", "-qp", strconv.Itoa(s.QP)}
	}
	return []string{
		"-c:v", "libx264", "-preset", s.Preset, "-crf", strconv.Itoa(s.CRF),
		"-profile:v", s.Profile, "-pix_fmt", "yuv420p",
	}
}
