// Package login 讓 Windows 登入時打開 DevDomain。
package login

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"devdomain/internal/host/runner"
)

// Command 是 devdomain-host 的哪個指令：登入時由 Windows 執行。
const Command = "login"

// Entry 是登入時要執行的一項。
type Entry struct {
	Key  string // 登錄檔的位置，空白是平常的。測試時換掉
	Name string
	Line string
}

// For 是這一套 DevDomain 的。host 是 devdomain-host 的位置，name 是 container 的名稱，每一套不一樣。
func For(key, host, name string) Entry {
	title, line := "DevDomain", hidden(host)+" "+Command
	if name != "devdomain" {
		title, line = title+" "+name, line+" "+runner.Quote(name)
	}
	return Entry{Key: key, Name: title, Line: line}
}

// Wait 等到 docker 或 podman 開好、而且裡面有這一套，回傳是哪一個。使用者可能很晚才打開，所以一直等。
// wanted 是還要不要開，等的時候設定可能關掉了，那時回傳空白。
func Wait(ctx context.Context, engines []string, name string, every time.Duration, wanted func() bool) (engine string) {
	for wanted() {
		for _, e := range engines {
			if has(ctx, e, name) {
				return e
			}
		}
		select {
		case <-ctx.Done():
			return ""
		case <-time.After(every):
		}
	}
	return ""
}

func has(ctx context.Context, engine, name string) bool {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, engine, "ps", "-a", "--filter", "name=^"+name+"$", "--format", "{{.Names}}")
	runner.Hide(cmd)
	out, err := cmd.Output()
	return err == nil && strings.TrimSpace(string(out)) == name
}

// Open 啟動 DevDomain，不打開網頁。folder 是放 devdomain.cmd 的資料夾。
func Open(folder, engine, name string, log io.Writer) error {
	cmd := runner.Background(runner.Quote(filepath.Join(folder, "devdomain.cmd")) + " launch --quiet")
	cmd.Env = append(os.Environ(), "DEVDOMAIN_ENGINE="+engine, "DEVDOMAIN_NAME="+name)
	cmd.Stdout, cmd.Stderr = log, log
	return cmd.Run()
}
