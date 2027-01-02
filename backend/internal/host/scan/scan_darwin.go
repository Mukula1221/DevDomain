package scan

import (
	"os/exec"
	"strconv"
	"strings"
)

func Sockets() ([]Socket, error) { return lsof("-iTCP", "-sTCP:LISTEN") }

// Datagrams 是開著的 UDP port。
func Datagrams() ([]Socket, error) { return lsof("-iUDP") }

func lsof(which ...string) ([]Socket, error) {
	out, err := exec.Command("lsof", append([]string{"-nP", "-Fptn"}, which...)...).Output()
	if len(out) == 0 && err != nil {
		if _, none := err.(*exec.ExitError); none {
			return nil, nil // 沒有任何 port 開著時，lsof 會回傳 1
		}
		return nil, err
	}
	return parseLsof(string(out)), nil
}

func Inspect(pid int) (Process, error) {
	id := strconv.Itoa(pid)
	out, _ := exec.Command("ps", "-ww", "-o", "ppid=,lstart=,command=", "-p", id).Output()
	p, err := parsePS(pid, string(out))
	if err != nil {
		return p, err
	}
	cwd, _ := exec.Command("lsof", "-a", "-p", id, "-d", "cwd", "-Fn").Output()
	for line := range strings.Lines(string(cwd)) {
		if path, ok := strings.CutPrefix(strings.TrimSpace(line), "n"); ok {
			p.Folder = path
		}
	}
	return p, nil
}

func look(pid int) (Process, bool) {
	out, _ := exec.Command("ps", "-o", "ppid=,lstart=,command=", "-p", strconv.Itoa(pid)).Output()
	p, err := parsePS(pid, string(out))
	return p, err == nil
}

func parentOf(pid int) (int, bool) {
	p, ok := look(pid)
	return p.Parent, ok
}

func birthday(pid int) (int64, bool) {
	p, ok := look(pid)
	return p.Started, ok
}

func childrenOf() map[int][]int {
	out, _ := exec.Command("ps", "-axo", "ppid=,pid=").Output()
	children := map[int][]int{}
	for line := range strings.Lines(string(out)) {
		var ids [2]int
		for i, f := range strings.Fields(line) {
			if i < 2 {
				ids[i], _ = strconv.Atoi(f)
			}
		}
		children[ids[0]] = append(children[ids[0]], ids[1])
	}
	return children
}

// Started 在 macOS 上每查一次都要開一個 ps，每秒查幾十個會很吃資源，所以不分辨 PID 換了沒。
func Started(int) (int64, bool) { return 0, true }
