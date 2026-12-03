// Package config は環境変数から transcoder の設定を読む。
package config

import (
	"fmt"
	"os"
	"strings"
	"time"
)

type Config struct {
	// 待ち受けるアドレス。proxy からだけ受けるので既定は 127.0.0.1
	ListenAddr    string
	MirakurunURL  string
	EPGStationURL string
	// HLS の出力先。起動時と終了時に中身を消す
	WorkDir string
	FFmpeg  string
	// ライブの TS を整える tsreadex
	TSReadEx string
	// vaapi か software
	HWAccel     string
	VAAPIDevice string
	// ライブ視聴で Mirakurun に渡す優先度。EPGStation の録画（既定 2）より低くして、録画に譲る
	MirakurunPriority int
	// トップページで流しておく再生の優先度。Mirakurun の番組表の取得と同じ -1 にして、
	// 視聴（0 以上）と録画に必ず譲る。0 以上でないと使用中のチューナーを奪わないので、番組表の取得も邪魔しない
	MirakurunAmbientPriority int
	// heartbeat がこの時間来なければセッションを終える
	SessionTimeout time.Duration
	// 選局を待つ最大時間。チューナーが空かないと Mirakurun は応答を返さずに待たせる
	TuneTimeout time.Duration
}

func Load() (Config, error) {
	c := Config{
		ListenAddr:               env("TRANSCODER_LISTEN", "127.0.0.1:8082"),
		MirakurunURL:             strings.TrimRight(env("MIRAKURUN_URL", "http://127.0.0.1:40772"), "/"),
		EPGStationURL:            strings.TrimRight(env("EPGSTATION_URL", "http://127.0.0.1:8888"), "/"),
		WorkDir:                  env("TRANSCODER_WORK_DIR", "/tmp/kagami-transcoder"),
		FFmpeg:                   env("FFMPEG", "ffmpeg"),
		TSReadEx:                 env("TSREADEX", "tsreadex"),
		HWAccel:                  env("TRANSCODER_HWACCEL", "vaapi"),
		VAAPIDevice:              env("VAAPI_DEVICE", "/dev/dri/renderD128"),
		MirakurunPriority:        0,
		MirakurunAmbientPriority: -1,
		SessionTimeout:           30 * time.Second,
		TuneTimeout:              15 * time.Second,
	}
	if c.HWAccel != "vaapi" && c.HWAccel != "software" {
		return c, fmt.Errorf("TRANSCODER_HWACCEL は vaapi か software: %q", c.HWAccel)
	}
	return c, nil
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
