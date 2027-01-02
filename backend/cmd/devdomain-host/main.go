// devdomain-host 在使用者的電腦上跑，認出開發 server，讓網域自動偵測。
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"devdomain/internal/host"
	"devdomain/internal/host/command"
	"devdomain/internal/host/control"
	"devdomain/internal/host/login"
	"devdomain/internal/host/runner"
	"devdomain/internal/host/upgrade"
	"devdomain/lang"
)

// version 在打包時填入。
var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "hold" { // 包在每個 server 外面的那一層
		os.Exit(runner.Hold(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "leash" { // 包在 ssh 外面的那一層
		os.Exit(runner.Leash(os.Args[2:]))
	}
	if len(os.Args) == 3 && os.Args[1] == upgrade.FinishCommand { // 更新自己時換檔案的那個程式
		if err := upgrade.Finish(os.Args[2], os.Stdout); err != nil {
			fail(err)
		}
		return
	}
	o, err := control.OptionsFromEnv(version)
	if err != nil {
		fail(err)
	}
	action := ""
	if len(os.Args) > 1 {
		action = os.Args[1]
	}
	switch action {
	case "serve":
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		err = host.Serve(ctx, o)
	case "start":
		err = host.Start(o)
	case "stop":
		err = host.Stop(o)
	case login.Command: // 登入 Windows 時執行。可能要等很久，所以自己不做別的事
		if len(os.Args) > 2 {
			o.Container = os.Args[2]
		}
		err = host.Login(context.Background(), o)
	case "version":
		fmt.Println(version)
	case "run":
		os.Exit(command.RunHere(os.Args[2:], o, os.Stderr))
	case "help":
		fmt.Println(command.Usage(o.Lang))
	default:
		os.Exit(command.Run(os.Args[1:], o, os.Stdin, os.Stdout, os.Stderr))
	}
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, lang.Say(lang.Console(), err))
	os.Exit(1)
}
