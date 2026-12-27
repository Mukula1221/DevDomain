package scan

import (
	"net/netip"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// macOS 沒有 /proc，用 lsof 和 ps 的輸出來查。解析放在這裡，每個系統都測得到。

// parseLsof 讀 lsof -Fptn 的輸出：每行一個欄位，第一個字是欄位名稱。
func parseLsof(out string) []Socket {
	var sockets []Socket
	pid, v6 := 0, false
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		switch value := line[1:]; line[0] {
		case 'p':
			pid, _ = strconv.Atoi(value)
		case 't':
			v6 = value == "IPv6"
		case 'n':
			if port, ok := strings.CutPrefix(value, "*:"); ok {
				value = "0.0.0.0:" + port
				if v6 {
					value = "[::]:" + port
				}
			}
			if addr, err := netip.ParseAddrPort(value); err == nil {
				sockets = append(sockets, Socket{pid, addr})
			}
		}
	}
	return sockets
}

// parsePS 讀 ps -o ppid=,lstart=,command= 的輸出。開始時間固定是五個欄位，例如 Sat Dec 26 23:44:05 2026。
func parsePS(pid int, out string) (Process, error) {
	f := strings.Fields(out)
	if len(f) < 7 {
		return Process{}, ErrGone
	}
	at, err := time.ParseInLocation("Mon Jan 2 15:04:05 2006", strings.Join(f[1:6], " "), time.Local)
	if err != nil {
		return Process{}, err
	}
	parent, err := strconv.Atoi(f[0])
	if err != nil {
		return Process{}, err
	}
	return Process{PID: pid, Parent: parent, Started: at.UnixNano(), Name: filepath.Base(f[6]), Command: strings.Join(f[6:], " ")}, nil
}
