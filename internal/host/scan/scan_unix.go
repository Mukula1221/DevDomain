//go:build unix

package scan

import (
	"context"
	"os"
	"syscall"
	"time"
)

// WaitExit 等到程式結束或 ctx 結束。
func WaitExit(ctx context.Context, p Process) {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		if at, alive := birthday(p.PID); !alive || (p.Started != 0 && at != p.Started) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Kill 停掉程式和底下的所有程式。先請對方正常結束，兩秒後還在才強制關掉。
func Kill(pid int) error {
	targets := append([]int{pid}, walk(pid, childrenOf(), birthday)...)
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		return err
	}
	for _, id := range targets[1:] {
		syscall.Kill(id, syscall.SIGTERM) // 上層結束時可能已經把它關掉了
	}
	for range 40 {
		left := targets[:0]
		for _, id := range targets {
			if _, alive := birthday(id); alive {
				left = append(left, id)
			}
		}
		if targets = left; len(targets) == 0 {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, id := range targets {
		syscall.Kill(id, syscall.SIGKILL)
	}
	return nil
}

// Elevated 是目前有沒有用系統管理員身分執行。
func Elevated() bool { return os.Geteuid() == 0 }
