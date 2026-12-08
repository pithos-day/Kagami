// Package config は環境変数から transcoder の設定を読む。
package config

import (
	"fmt"
	"os"
	"strconv"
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
	// heartbeat がこの時間来なければセッションを終える
	SessionTimeout time.Duration
	// 選局を待つ最大時間。チューナーが空かないと Mirakurun は応答を返さずに待たせる
	TuneTimeout time.Duration
	// ライブの見た区間を残す合計の上限（バイト）
	TimeshiftMaxBytes int64
	// ライブの見た区間を残す長さ
	TimeshiftKeep time.Duration
	// ライブで受け取った元の TS を残す合計の上限（バイト）。0 なら残さない
	RawTSMaxBytes int64
	// ライブを見ていた人がいなくなってから受信を続ける長さ
	LiveLinger time.Duration
	// 録画を保存用の mp4 にエンコードする作業場所。数 GB 使うので、永続化したディスクに置く
	ArchiveDir string
	// 再生バーのスプライト画像（録画 1 本で 1〜2MB）を置く場所。作り直しを減らすため、永続化したディスクに置く
	StoryboardDir string
	// 録画から覚えた局のウォーターマークの型と、型を作るために残すコマ（局ごとに数 MB）を置く場所。空なら覚えない
	WatermarkDir string
	// 録画から集めた CM（音の指紋と 360p の映像。CM 1 本で 2MB ほど）を置く場所
	CMLibraryDir string
	// CMSignalsDir は録画ごとの CM の手がかり（解析の結果）を残す場所。空なら残さない
	CMSignalsDir string
	// スプライト画像を残す録画の数。超えたら古いものから消す
	StoryboardKeep int
	FFprobe        string
	// tuner-signal の URL（チューナーの C/N を読む）。空なら C/N は出さない
	TunerSignalURL string
	// Kagami の server の URL。起動したときにエンコード設定を読む。空なら既定の設定で変換する
	ServerURL string
}

func Load() (Config, error) {
	c := Config{
		ListenAddr:        env("TRANSCODER_LISTEN", "127.0.0.1:8082"),
		MirakurunURL:      strings.TrimRight(env("MIRAKURUN_URL", "http://127.0.0.1:40772"), "/"),
		EPGStationURL:     strings.TrimRight(env("EPGSTATION_URL", "http://127.0.0.1:8888"), "/"),
		WorkDir:           env("TRANSCODER_WORK_DIR", "/tmp/kagami-transcoder"),
		FFmpeg:            env("FFMPEG", "ffmpeg"),
		FFprobe:           env("FFPROBE", "ffprobe"),
		ArchiveDir:        env("TRANSCODER_ARCHIVE_DIR", "/tmp/kagami-archive"),
		StoryboardDir:     env("TRANSCODER_STORYBOARD_DIR", "/tmp/kagami-storyboard"),
		StoryboardKeep:    500,
		WatermarkDir:      env("TRANSCODER_WATERMARK_DIR", "/tmp/kagami-watermarks"),
		CMLibraryDir:      env("TRANSCODER_CM_LIBRARY_DIR", "/tmp/kagami-cmlibrary"),
		CMSignalsDir:      env("TRANSCODER_CM_SIGNALS_DIR", "/tmp/kagami-cmsignals"),
		TSReadEx:          env("TSREADEX", "tsreadex"),
		HWAccel:           env("TRANSCODER_HWACCEL", "vaapi"),
		VAAPIDevice:       env("VAAPI_DEVICE", "/dev/dri/renderD128"),
		MirakurunPriority: 0,
		SessionTimeout:    30 * time.Second,
		TuneTimeout:       15 * time.Second,
		TunerSignalURL:    strings.TrimRight(os.Getenv("TUNER_SIGNAL_URL"), "/"),
		ServerURL:         strings.TrimRight(os.Getenv("SERVER_URL"), "/"),
	}
	gb, err := strconv.ParseFloat(env("TIMESHIFT_MAX_GB", "60"), 64)
	if err != nil || gb < 0 {
		return c, fmt.Errorf("TIMESHIFT_MAX_GB は 0 以上の数: %q", os.Getenv("TIMESHIFT_MAX_GB"))
	}
	c.TimeshiftMaxBytes = int64(gb * 1e9)
	hours, err := strconv.ParseFloat(env("TIMESHIFT_KEEP_HOURS", "3"), 64)
	if err != nil || hours <= 0 {
		return c, fmt.Errorf("TIMESHIFT_KEEP_HOURS は 0 より大きい数: %q", os.Getenv("TIMESHIFT_KEEP_HOURS"))
	}
	c.TimeshiftKeep = time.Duration(hours * float64(time.Hour))
	rawGB, err := strconv.ParseFloat(env("TIMESHIFT_RAW_MAX_GB", "60"), 64)
	if err != nil || rawGB < 0 {
		return c, fmt.Errorf("TIMESHIFT_RAW_MAX_GB は 0 以上の数: %q", os.Getenv("TIMESHIFT_RAW_MAX_GB"))
	}
	c.RawTSMaxBytes = int64(rawGB * 1e9)
	linger, err := strconv.ParseFloat(env("LIVE_LINGER_MINUTES", "3"), 64)
	if err != nil || linger < 0 {
		return c, fmt.Errorf("LIVE_LINGER_MINUTES は 0 以上の数: %q", os.Getenv("LIVE_LINGER_MINUTES"))
	}
	c.LiveLinger = time.Duration(linger * float64(time.Minute))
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
