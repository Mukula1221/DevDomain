package scan

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func Sockets() ([]Socket, error) {
	listening := map[string]netip.AddrPort{} // inode → 位址
	for _, file := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		b, err := os.ReadFile(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue // 沒有開 IPv6
		}
		if err != nil {
			return nil, fmt.Errorf("查不到開著的 port：%w", err)
		}
		for line := range strings.Lines(string(b)) {
			f := strings.Fields(line)
			if len(f) < 10 || f[3] != "0A" {
				continue
			}
			if addr, ok := parseProcAddr(f[1]); ok {
				listening[f[9]] = addr
			}
		}
	}
	var out []Socket
	for _, pid := range pids() {
		fds, err := os.ReadDir(fmt.Sprintf("/proc/%d/fd", pid))
		if err != nil {
			continue // 別的使用者的程式
		}
		for _, fd := range fds {
			link, _ := os.Readlink(fmt.Sprintf("/proc/%d/fd/%s", pid, fd.Name()))
			inode, ok := strings.CutPrefix(link, "socket:[")
			if addr, found := listening[strings.TrimSuffix(inode, "]")]; ok && found {
				out = append(out, Socket{pid, addr})
			}
		}
	}
	return out, nil
}

// parseProcAddr 讀 0100007F:0BB8 這種寫法。每四個 byte 一組，順序是反的。
func parseProcAddr(s string) (netip.AddrPort, bool) {
	host, port, ok := strings.Cut(s, ":")
	raw, err := hex.DecodeString(host)
	n, perr := strconv.ParseUint(port, 16, 16)
	if !ok || err != nil || perr != nil {
		return netip.AddrPort{}, false
	}
	for i := 0; i+4 <= len(raw); i += 4 {
		binary.BigEndian.PutUint32(raw[i:], binary.LittleEndian.Uint32(raw[i:]))
	}
	addr, ok := netip.AddrFromSlice(raw)
	return netip.AddrPortFrom(addr, uint16(n)), ok
}

func pids() []int {
	entries, _ := os.ReadDir("/proc")
	var out []int
	for _, e := range entries {
		if n, err := strconv.Atoi(e.Name()); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// stat 讀狀態、上層程式和開始時間。程式名稱裡可能有空白和括號，所以從最後一個括號往後切。
func stat(pid int) (parent int, started int64, ok bool) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	i := strings.LastIndexByte(string(b), ')')
	if err != nil || i < 0 {
		return 0, 0, false
	}
	f := strings.Fields(string(b[i+1:]))
	if len(f) < 20 || f[0] == "Z" { // Z 是已經結束、還沒被回收的程式
		return 0, 0, false
	}
	parent, _ = strconv.Atoi(f[1])
	started, _ = strconv.ParseInt(f[19], 10, 64)
	return parent, started, true
}

func parentOf(pid int) (int, bool) {
	parent, _, ok := stat(pid)
	return parent, ok
}

func birthday(pid int) (int64, bool) {
	_, at, ok := stat(pid)
	return at, ok
}

func childrenOf() map[int][]int {
	out := map[int][]int{}
	for _, pid := range pids() {
		if parent, _, ok := stat(pid); ok {
			out[parent] = append(out[parent], pid)
		}
	}
	return out
}

func Inspect(pid int) (Process, error) {
	parent, started, ok := stat(pid)
	if !ok {
		return Process{}, ErrGone
	}
	p := Process{PID: pid, Parent: parent, Started: started}
	if b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid)); err == nil {
		args := strings.Split(strings.TrimRight(string(b), "\x00"), "\x00")
		p.Command, p.Name = strings.Join(args, " "), filepath.Base(args[0])
	}
	p.Folder, _ = os.Readlink(fmt.Sprintf("/proc/%d/cwd", pid)) // 沒有權限時留空白
	return p, nil
}

// Started 是程式開始的時間，用來分辨 PID 是不是已經換了別的程式。
func Started(pid int) (int64, bool) { return birthday(pid) }
