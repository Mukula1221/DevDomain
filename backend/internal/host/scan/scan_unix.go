//go:build unix

package scan

import (
	"context"
	"os"
	"syscall"
	"time"
)

// Born 跟 Started 一樣，但是在 macOS 上也會真的去查。每查一次都要開一個 ps，只有很少查的地方才用。
func Born(pid int) (int64, bool) { return birthday(pid) }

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

// Ask 請程式和底下的所有程式正常結束，回傳通知了哪些。
func Ask(pid int) ([]Process, error) {
	var asked []Process
	for _, id := range append([]int{pid}, walk(pid, childrenOf(), birthday)...) {
		at, _ := birthday(id)
		asked = append(asked, Process{PID: id, Started: at})
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		return nil, err
	}
	for _, p := range asked[1:] {
		syscall.Kill(p.PID, syscall.SIGTERM) // 上層結束時可能已經把它關掉了
	}
	return asked, nil
}

// Kill 停掉程式和底下的所有程式。先請對方正常結束，兩秒後還在才強制關掉。
func Kill(pid int) error {
	asked, err := Ask(pid)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, p := range asked {
		WaitExit(ctx, p)
	}
	for _, p := range asked {
		if at, alive := birthday(p.PID); alive && at == p.Started {
			syscall.Kill(p.PID, syscall.SIGKILL)
		}
	}
	return nil
}

// Elevated 是目前有沒有用系統管理員身分執行。
func Elevated() bool { return os.Geteuid() == 0 }
