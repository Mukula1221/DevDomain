// devdomain 是整個服務唯一的執行檔。container 啟動時跑 serve，其他時候當成指令用。
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"devdomain/internal/app"
	"devdomain/internal/cli"
	"devdomain/internal/engine"
	"devdomain/internal/webui"
	"devdomain/lang"
)

// version 在打包時填入。
var version = "dev"

func main() {
	options, err := app.OptionsFromEnv(version)
	if err != nil {
		fmt.Fprintln(os.Stderr, lang.Say(lang.Console(), err))
		os.Exit(1)
	}
	args := os.Args[1:]
	if len(args) == 1 && args[0] == "serve" {
		if options.UI {
			err = app.ServeUI(options, version, webui.Files())
		} else {
			err = app.ServeCmd(options)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "devdomain:", lang.Say(lang.Console(), err))
			os.Exit(1)
		}
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	e, err := engine.Open(options)
	if err != nil {
		fmt.Fprintln(os.Stderr, lang.Say(lang.Console(), err))
		os.Exit(1)
	}
	if len(args) == 1 && args[0] == engine.StopLaterCommand {
		if e.StopLater(ctx) != nil {
			os.Exit(1)
		}
		return
	}
	if !options.UI {
		if err := e.Caddy.Versions.Settle(); err != nil {
			fmt.Fprintln(os.Stderr, lang.Say(lang.Console(), err))
		}
	}
	a := &cli.App{Engine: e, Version: version, Lang: lang.Console(), In: os.Stdin, Out: os.Stdout, Err: os.Stderr}
	code := a.Run(ctx, args)
	stop()
	os.Exit(code)
}
