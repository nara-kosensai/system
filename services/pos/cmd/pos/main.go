// pos は模擬店のレジ（POS。SPEC-21）のサーバー。DB は services/system と共用で、移行は `hr migrate up` で適用する。
//
//	pos serve     HTTP サーバー（既定 :3003。POS_ADDR）とワーカー
//	pos version   版を表示する
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/fumikun/hr/libs/go/platform/logging"
	"github.com/fumikun/hr/libs/go/platform/logsafe"
	"github.com/fumikun/hr/services/pos/internal/app"
	"github.com/fumikun/hr/services/pos/internal/config"
)

// version はビルド時に -ldflags "-X main.version=..." で埋め込む。
var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 1 {
		return usage()
	}
	switch args[0] {
	case "version":
		fmt.Println(version)
		return nil
	case "serve":
		return serve()
	}
	return usage()
}

func usage() error { return errors.New("usage: pos serve | pos version") }

func serve() error {
	level, err := logging.ParseLevel(os.Getenv("LOG_LEVEL"))
	if err != nil {
		return err
	}
	// 秘密情報は伏せ、値は安全にする（19-FR-22）
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level, ReplaceAttr: logsafe.ReplaceAttr}))
	slog.SetDefault(log)
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	srv, cleanup, err := app.Build(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer cleanup()
	// 要る移行がまだなら、起動しない（テーブルがないまま動くのを防ぐ）
	if err := app.CheckSchema(ctx, srv.Pool); err != nil {
		return err
	}
	return srv.Run(ctx)
}
