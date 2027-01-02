package command

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/host/control"
	"devdomain/internal/host/project"
	"devdomain/internal/host/runner"
	"devdomain/internal/host/scan"
	"devdomain/lang"
)

var runUsage = lang.T("用法：devdomain run [--as 專案] <指令>\n例如：devdomain run npm run dev")

// RunHere 是 devdomain run：在目前的終端機執行指令，給它一個空的 port，並接上專案。
func RunHere(args []string, o control.Options, errOut io.Writer) int {
	as := ""
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		if args[0] == "--as" && len(args) > 1 {
			as, args = args[1], args[2:]
			continue
		}
		if args[0] != "--" {
			fmt.Fprintf(errOut, "%s\n%s\n", lang.T("沒有「{arg}」這個選項。", args[0]).In(o.Lang), runUsage.In(o.Lang))
			return 2
		}
		args = args[1:]
		break
	}
	if len(args) == 0 {
		fmt.Fprintln(errOut, runUsage.In(o.Lang))
		return 2
	}
	folder, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(errOut, lang.Say(o.Lang, err))
		return 1
	}
	client := control.Local(o)
	attach := func(port int) (got control.Attached, err error) {
		err = client.Call(context.Background(), "POST", "attach", map[string]any{"pid": os.Getpid(), "folder": folder, "project": as, "port": port}, &got)
		return got, err
	}
	got, err := attach(0)
	if err != nil {
		fmt.Fprintln(errOut, lang.Say(o.Lang, err))
		return 1
	}
	fmt.Fprintln(errOut, lang.T("DevDomain：就緒後請開啟{url}", config.SecureURL(got.Domain, o.HTTPSPort)).In(o.Lang))

	ready := project.Prepare(folder, commandLine(args), got.Port, got.Usual)
	cmd := runner.Shell(ready.Command)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), ready.Env...)
	signals := make(chan os.Signal, 8)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM) // 等指令自己收尾，不能先結束
	defer signal.Stop(signals)
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(errOut, lang.T("無法啟動：{why}", err).In(o.Lang))
		return 1
	}
	exited := make(chan struct{})
	defer close(exited)
	var mu sync.Mutex
	var asked []scan.Process // 通知過要停的
	go func() {
		for {
			select {
			case <-exited:
				return
			case s := <-signals:
				mu.Lock()
				asked = append(asked, runner.PassOn(cmd, s)...)
				mu.Unlock()
			}
		}
	}()
	go func() { // devdomain-host 重開過的話，要再說一次
		for {
			select {
			case <-exited:
				return
			case <-time.After(5 * time.Second):
				client = control.Local(o)
				attach(got.Port) // 沒開也沒關係，下次再試
			}
		}
	}()
	err = cmd.Wait()
	mu.Lock()
	defer mu.Unlock()
	for _, p := range asked { // sh 會先結束，server 可能還在收尾
		scan.WaitExit(context.Background(), p)
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		fmt.Fprintln(errOut, lang.Say(o.Lang, err))
		return 1
	}
	return runner.ExitCode(cmd.ProcessState)
}

// commandLine 把參數接回一行指令。只有一個參數時，當成使用者自己寫好的整行。
func commandLine(args []string) string {
	if len(args) == 1 {
		if _, err := os.Stat(args[0]); err != nil {
			return args[0]
		}
	}
	out := make([]string, len(args))
	for i, arg := range args {
		out[i] = runner.Quote(arg)
	}
	return strings.Join(out, " ")
}
