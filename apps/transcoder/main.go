// kagami-transcoder は Mirakurun のライブと EPGStation の録画を HLS に変換して配信する。
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/api"
	"github.com/pithos-day/kagami/apps/transcoder/internal/config"
	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
	"github.com/pithos-day/kagami/apps/transcoder/internal/session"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(logger); err != nil {
		logger.Error("終了します", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	// 前回の異常終了で残った出力を消す
	if err := resetDir(cfg.WorkDir); err != nil {
		return err
	}
	defer os.RemoveAll(cfg.WorkDir)

	rt := media.Runtime{
		FFmpeg:                   cfg.FFmpeg,
		TSReadEx:                 cfg.TSReadEx,
		Encoder:                  media.Encoder{HWAccel: cfg.HWAccel, VAAPIDevice: cfg.VAAPIDevice},
		MirakurunURL:             cfg.MirakurunURL,
		EPGStationURL:            cfg.EPGStationURL,
		MirakurunPriority:        cfg.MirakurunPriority,
		MirakurunAmbientPriority: cfg.MirakurunAmbientPriority,
		TuneTimeout:              cfg.TuneTimeout,
		Logger:                   logger,
	}
	sessions := session.NewManager(func(src media.Source, q media.Quality, dir string) session.Pipeline {
		return rt.Start(src, q, dir)
	}, cfg.WorkDir, cfg.SessionTimeout, logger)
	defer sessions.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				sessions.Expire()
			}
		}
	}()

	server := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           api.NewHandler(sessions, logger),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- server.ListenAndServe() }()
	logger.Info("起動しました", "listen", cfg.ListenAddr, "hwaccel", cfg.HWAccel)

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	logger.Info("停止します")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func resetDir(dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return os.MkdirAll(dir, 0o755)
}
