// kagami-server は Kagami の入り口。ログインとアカウントを管理し、EPGStation と transcoder に転送する。
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/server"
	"github.com/pithos-day/kagami/apps/server/internal/store"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// envOnOff は on か off の環境変数を読む
func envOnOff(key, fallback string) (string, error) {
	v := env(key, fallback)
	if v != "on" && v != "off" {
		return "", fmt.Errorf("%s は on / off のどちらか: %s", key, v)
	}
	return v, nil
}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	dataFile := filepath.Join(env("SERVER_DATA_DIR", "/data"), "kagami.json")

	if len(os.Args) > 1 {
		if err := runCommand(os.Args[1:], dataFile); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	if err := run(logger, dataFile); err != nil {
		logger.Error("起動できません", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger, dataFile string) error {
	epg, err := url.Parse(strings.TrimRight(env("EPGSTATION_URL", "http://127.0.0.1:8888"), "/"))
	if err != nil {
		return err
	}
	transcoder, err := url.Parse(strings.TrimRight(env("TRANSCODER_URL", "http://127.0.0.1:8082"), "/"))
	if err != nil {
		return err
	}
	jikkyo, err := url.Parse(strings.TrimRight(env("NX_JIKKYO_URL", "https://nx-jikkyo.tsukumijima.net"), "/"))
	if err != nil {
		return err
	}
	nico, err := url.Parse(strings.TrimRight(env("NICO_API_URL", "https://nvapi.nicovideo.jp"), "/"))
	if err != nil {
		return err
	}
	s, err := store.Open(dataFile)
	if err != nil {
		return err
	}

	warm := env("HOME_WARM", server.WarmAuto)
	if warm != server.WarmAuto && warm != server.WarmOn && warm != server.WarmOff {
		return fmt.Errorf("HOME_WARM は auto / on / off のどれか: %s", warm)
	}

	// アプリ名とアイコン。アイコンはデータのディレクトリからの相対パスでも書ける
	dataDir := filepath.Dir(dataFile)
	appIcon := env("APP_ICON", "")
	if appIcon != "" && !filepath.IsAbs(appIcon) {
		appIcon = filepath.Join(dataDir, appIcon)
	}
	if appIcon != "" {
		if _, err := os.Stat(appIcon); err != nil {
			return fmt.Errorf("APP_ICON の画像を読めません: %w", err)
		}
	}

	// 「このアプリについて」のページを出すか（on / off）
	about, err := envOnOff("APP_ABOUT", "on")
	if err != nil {
		return err
	}

	// 録画を保存用の mp4 に自動でエンコードするか（on / off）と、元の TS を残す時間
	archive, err := envOnOff("ARCHIVE", "off")
	if err != nil {
		return err
	}
	archiveExisting, err := envOnOff("ARCHIVE_EXISTING", "off")
	if err != nil {
		return err
	}
	retentionHours, err := strconv.ParseFloat(env("ARCHIVE_TS_RETENTION_HOURS", "48"), 64)
	if err != nil || retentionHours < 0 {
		return fmt.Errorf("ARCHIVE_TS_RETENTION_HOURS は 0 以上の数: %s", os.Getenv("ARCHIVE_TS_RETENTION_HOURS"))
	}

	programs, err := server.OpenProgramArchive(filepath.Join(dataDir, "programs.json"))
	if err != nil {
		return fmt.Errorf("残しておいた番組を読めません: %w", err)
	}

	cfg := server.Config{
		EPGStationURL:      epg,
		TranscoderURL:      transcoder,
		JikkyoURL:          jikkyo,
		NicoAPIURL:         nico,
		AvatarDir:          filepath.Join(dataDir, "avatars"),
		HistoryDir:         filepath.Join(dataDir, "history"),
		CommentsDir:        filepath.Join(dataDir, "comments"),
		ClipsDir:           filepath.Join(dataDir, "clips"),
		ThumbnailsDir:      filepath.Join(dataDir, "thumbnails"),
		AppName:            env("APP_NAME", ""),
		TVAgentDir:         env("TV_AGENT_DIR", ""),
		AppIcon:            appIcon,
		HideAbout:          about == "off",
		Archive:            archive == "on",
		ArchiveExisting:    archiveExisting == "on",
		ArchiveDir:         filepath.Join(dataDir, "archive"),
		ArchiveTSRetention: time.Duration(retentionHours * float64(time.Hour)),
		Programs:           programs,
		LiveThumbnails:     server.NewLiveThumbnails(),
		CanceledReserves:   &server.CanceledReserves{},
		Logger:             logger,
	}
	server.FailUnfinishedClips(cfg, s)
	listen := env("SERVER_LISTEN", "127.0.0.1:8083")
	httpServer := &http.Server{
		Addr:              listen,
		Handler:           server.New(cfg, s),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	warmDone := make(chan struct{})
	go func() {
		defer close(warmDone)
		server.KeepHomeWarm(ctx, cfg, s, warm)
	}()
	go server.KeepStorageLimit(ctx, cfg, s)
	go server.KeepRecordingComments(ctx, cfg, s)
	go server.KeepRecordedOwners(ctx, cfg, s)
	go server.KeepArchive(ctx, cfg, s)
	go server.KeepTrash(ctx, cfg, s)
	go server.KeepHistory(ctx, cfg, s)
	go server.KeepPrograms(ctx, cfg)
	go server.KeepCMLibrary(ctx, cfg, s)
	go server.KeepLiveThumbnails(ctx, cfg, s)
	go server.KeepNotifications(ctx, cfg, s)
	// 終了時は流しておいた変換を止めてから抜ける
	defer func() {
		stop()
		<-warmDone
	}()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdown)
	}()

	logger.Info("起動しました", "listen", listen, "setupRequired", s.SetupRequired(), "homeWarm", warm,
		"archive", archive, "archiveExisting", archiveExisting, "archiveTSRetentionHours", retentionHours)
	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// runCommand は管理用のコマンド。サーバーを止めてから実行する（動いているサーバーが上書きするため）
func runCommand(args []string, dataFile string) error {
	switch args[0] {
	case "reset-password":
		if len(args) != 2 {
			return errors.New("使い方: kagami-server reset-password <ユーザー名>（新しいパスワードを標準入力から読む）")
		}
		s, err := store.Open(dataFile)
		if err != nil {
			return err
		}
		fmt.Fprint(os.Stderr, "新しいパスワード: ")
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return err
		}
		if err := s.SetPasswordByName(args[1], strings.TrimRight(line, "\r\n")); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "変更しました")
		return nil
	default:
		return fmt.Errorf("不明なコマンド: %s", args[0])
	}
}
