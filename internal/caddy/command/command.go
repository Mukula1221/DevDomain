// Package command 執行 Caddy 的執行檔，不會動到正在跑的那一個。
package command

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"regexp"
	"strings"

	"devdomain/lang"
)

// ConfigError 是 Caddy 不接受設定時給的原因。
type ConfigError struct{ Message string }

func (e *ConfigError) Error() string { return e.Message }

// Validate 用指定的 Caddy 執行檔檢查設定，不會真的套用。
// env 要跟正式執行時一樣。檢查時 Caddy 也會讀寫憑證，用錯資料夾的話，在 container 裡一定會失敗。
func Validate(ctx context.Context, bin string, env []string, caddyfile string) error {
	_, err := run(ctx, bin, env, caddyfile, "validate", "--adapter", "caddyfile", "--config", "-")
	return err
}

// Adapt 把 Caddyfile 換成 JSON，不會真的執行。內容可能是別人寫的，所以不給 DevDomain 的環境變數，裡面有 devdomain-host 的 token。
func Adapt(ctx context.Context, bin, caddyfile string) (string, error) {
	return run(ctx, bin, []string{"HOME=/nonexistent"}, caddyfile, "adapt", "--adapter", "caddyfile", "--config", "-")
}

// HashPassword 用 Caddy 自己的指令算密碼雜湊。密碼從 stdin 給，不會出現在程序清單裡。
func HashPassword(ctx context.Context, bin, plain string) (string, error) {
	out, err := run(ctx, bin, nil, plain+"\n", "hash-password", "--algorithm", "bcrypt")
	return strings.TrimSpace(out), err
}

// Version 讀執行檔的版本，例如 v2.11.9。
func Version(ctx context.Context, bin string) (string, error) {
	out, err := run(ctx, bin, nil, "", "version")
	if err != nil {
		return "", err
	}
	version, _, _ := strings.Cut(strings.TrimSpace(out), " ")
	return version, nil
}

var consoleErrorRE = regexp.MustCompile(`^\S+ \S+\t(?:\x1b\[[0-9;]*m)?ERROR(?:\x1b\[0m)?\t(.+)$`)

// LastError 從 Caddy 印出來的訊息裡找出最後一個錯誤的原因。
// 讀設定之前印的是 JSON，讀到設定之後照設定改印一般文字，舊版則是印「Error: 原因」。
func LastError(stderr string) string {
	found := ""
	for line := range strings.Lines(stderr) {
		line = strings.TrimSpace(line)
		var entry struct{ Level, Msg, Error string }
		if json.Unmarshal([]byte(line), &entry) == nil {
			if entry.Level == "error" {
				found = strings.TrimSpace(entry.Msg + " " + entry.Error)
			}
		} else if rest, ok := strings.CutPrefix(line, "Error: "); ok {
			found = rest
		} else if m := consoleErrorRE.FindStringSubmatch(line); m != nil {
			message, _, _ := strings.Cut(m[1], "\t{")
			found = strings.ReplaceAll(message, "\t", ": ")
		}
	}
	return found
}

func run(ctx context.Context, bin string, env []string, stdin string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.String(), nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if msg := LastError(stderr.String()); msg != "" {
		return "", &ConfigError{Message: msg}
	}
	return "", lang.T("執行 caddy {command}失敗：{why} {output}", args[0], err, strings.TrimSpace(stderr.String()))
}
