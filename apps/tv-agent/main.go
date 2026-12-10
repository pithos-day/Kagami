// kagami-tv は TV につないだ端末（Raspberry Pi など）で動くエージェント。
// Chromium を全画面で起動して Kagami の視聴用ページ（/tv）を開き、止まったら開き直す。
// TV のトークンを持ち、HDMI-CEC で TV を操作し、server が配る新しい版に自分で入れ替える
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
)

func usage() {
	fmt.Fprint(os.Stderr, `使い方:
  kagami-tv run [--state-dir DIR]                 Chromium を起動して視聴用ページを開き続ける
  kagami-tv set-server URL [--state-dir DIR]      config.json の server の URL を変える
  kagami-tv version                               このバイナリの SHA-256 を出す
`)
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	stateDir := fs.String("state-dir", defaultStateDir, "設定・トークン・Chromium のプロファイルを置くディレクトリ")
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	var err error
	switch cmd {
	case "version":
		var exe, sha string
		if exe, err = os.Executable(); err == nil {
			sha, err = fileSHA256(exe)
		}
		fmt.Println(sha)
	case "set-server":
		// URL は flag より前に書く（kagami-tv set-server URL --state-dir DIR）
		if len(args) == 0 {
			usage()
			os.Exit(2)
		}
		_ = fs.Parse(args[1:])
		err = state{dir: *stateDir}.setServer(args[0])
	case "run":
		_ = fs.Parse(args)
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		err = runAgent(ctx, state{dir: *stateDir}, logger)
		if errors.Is(err, errUpdated) {
			logger.Info(err.Error())
			err = nil
		}
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}
}
