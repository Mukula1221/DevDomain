package runner

import (
	"context"
	"io"
	"os"
	"os/exec"
	"time"
)

// Through 執行一個程式直到結束，印出來的隨時寫到 out。
// ctx 結束時連底下開的程式一起停，最多等 wait。DevDomain 當掉時也會停。
func Through(ctx context.Context, wait time.Duration, out io.Writer, env []string, program string, args ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, append([]string{"hold", wait.String(), "--", program}, args...)...)
	cmd.Env, cmd.Stdout, cmd.Stderr, cmd.WaitDelay = env, out, out, wait
	Hide(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer context.AfterFunc(ctx, func() { stdin.Close() })()
	err = cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}
