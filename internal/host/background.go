package host

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/host/control"
	"devdomain/internal/host/login"
	"devdomain/internal/host/view"
	"devdomain/lang"
)

const logLimit = 1 << 20

// Start 把自己放到背景，等到可以用才回來。已經有同一版、開在同樣的 port，就不用再開。
func Start(o control.Options) error {
	ctx := context.Background()
	same := func(s view.State) bool {
		return s.Version == o.Version && s.Port == o.Port && s.HTTPSPort == o.HTTPSPort && s.UIPort == o.UIPort
	}
	if s, err := control.Local(o).State(ctx); err == nil {
		if same(s) {
			return nil
		}
		if err := Stop(o); err != nil {
			return err
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(o.Dir, 0o755); err != nil {
		return err
	}
	file := o.Path("devdomain-host.log")
	if info, err := os.Stat(file); err == nil && info.Size() > logLimit {
		os.Remove(file) // 只是用來查問題的，太大就重新開始
	}
	log, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(exe, "serve")
	cmd.Dir, cmd.Stdout, cmd.Stderr = o.Dir, log, log
	if err := spawn(cmd); err != nil {
		return lang.T("無法啟動 devdomain-host：{why}", err)
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	for deadline := time.After(10 * time.Second); ; {
		if s, err := control.Local(o).State(ctx); err == nil && same(s) {
			return nil
		}
		select {
		case <-exited:
			return lang.T("無法啟動 devdomain-host：{why}", lastLine(file))
		case <-deadline:
			return lang.T("等待 10 秒仍未完成，請檢視{file}", file)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// loginLook 是登入之後，多久看一次 docker 或 podman 開好了沒有。
const loginLook = 10 * time.Second

// Login 等 docker 或 podman 開好，再把 DevDomain 打開。
func Login(ctx context.Context, o control.Options) error {
	engine := login.Wait(ctx, o.Engines, o.Container, loginLook, login.For(o.LoginKey, "", o.Container).On)
	if engine == "" {
		return nil
	}
	log, err := os.OpenFile(o.Path("devdomain-host.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	return login.Open(filepath.Dir(o.Dir), engine, o.Container, log)
}

func lastLine(file string) string {
	b, _ := os.ReadFile(file) // 讀不到就沒有原因可以說
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	return lines[len(lines)-1]
}

// Stop 請背景的程式結束，等到真的停了才回來。
func Stop(o control.Options) error {
	ctx, client := context.Background(), control.Local(o)
	s, err := client.State(ctx)
	if errors.Is(err, control.ErrDown) {
		return nil
	}
	if err != nil {
		return err
	}
	limit := 5 * time.Second
	if n := s.Ours(); n > 0 {
		fmt.Println(lang.T("正在停止由 DevDomain 啟動的{n}個伺服器", n).In(o.Lang))
		wait, _ := config.ParseDuration(s.Settings.StopWait) // 舊版沒有這個設定
		limit += wait + 5*time.Second
	}
	if err := client.Call(ctx, "POST", "quit", nil, nil); err != nil {
		return err
	}
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if _, err := client.State(ctx); errors.Is(err, control.ErrDown) {
			return nil
		}
	}
	return lang.T("無法停止 devdomain-host")
}
