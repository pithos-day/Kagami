package main

import (
	"context"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/pithos-day/kagami/apps/transcoder/internal/cmsignal"
	"github.com/pithos-day/kagami/apps/transcoder/internal/config"
	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
)

// 手で作った局のウォーターマークの型（watermarks/<network_id>.json）。ビルドのときに取り込む
//
//go:embed watermarks/*.json
var watermarkFiles embed.FS

func manualWatermarks() (map[int64]*cmsignal.WatermarkTemplate, error) {
	sub, err := fs.Sub(watermarkFiles, "watermarks")
	if err != nil {
		return nil, err
	}
	return cmsignal.LoadWatermarks(sub)
}

const watermarkUsage = `使い方: kagami-transcoder watermark [-name 局の名前] <videoFileId> <videoFileId>...

同じ局の録画ファイル（EPGStation の videoFileId）から局のウォーターマークの型を作り、JSON を標準出力に書く。
watermarks/<network_id>.json に保存してコミットすると、その局では録画から覚えた型より先に使う。
番組ロゴやテロップを型に入れないよう、作りの違う番組（ニュースと映画・アニメなど）を 3 本以上選ぶとよい。

例（手元から）:
  ssh <server> 'cd /data/kagami && docker compose exec -T transcoder kagami-transcoder watermark -name HBC 38 45 74' \
    > apps/transcoder/watermarks/32690.json
`

// runWatermark は kagami-transcoder watermark（手で型を作る）
func runWatermark(args []string, logger *slog.Logger) error {
	flags := flag.NewFlagSet("watermark", flag.ContinueOnError)
	flags.Usage = func() { fmt.Fprint(flags.Output(), watermarkUsage) }
	name := flags.String("name", "", "局の名前（型のファイルに書く）")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() < 2 {
		flags.Usage()
		return fmt.Errorf("録画ファイルを 2 つ以上指定してください")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	src := media.CMSource{Runtime: media.Runtime{EPGStationURL: cfg.EPGStationURL}}
	analyzer := cmsignal.Analyzer{FFmpeg: cfg.FFmpeg}
	var recordings [][][]uint8
	for _, arg := range flags.Args() {
		id, err := strconv.ParseInt(arg, 10, 64)
		if err != nil || id <= 0 {
			return fmt.Errorf("videoFileId が正しくありません: %s", arg)
		}
		logger.Info("録画を読んでいます", "videoFileId", id)
		signals, err := analyzer.Run(ctx, src.Input(id), cmsignal.Options{KeyframesOnly: true, Logo: true, Samples: cmsignal.LearnFrames})
		if err != nil {
			return fmt.Errorf("videoFileId %d: %w", id, err)
		}
		logger.Info("読みました", "videoFileId", id, "seconds", signals.Frames)
		recordings = append(recordings, signals.Samples)
	}
	t, err := cmsignal.LearnWatermark(recordings)
	if err != nil {
		return err
	}
	t.Name = *name
	logger.Info("型を作りました", "points", len(t.Points))
	return json.NewEncoder(os.Stdout).Encode(t)
}
