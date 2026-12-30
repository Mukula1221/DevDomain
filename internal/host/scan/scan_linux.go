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
	"sync"
	"time"

	"devdomain/lang"
)

// lookAgain 是隔多久把每個程式開的檔案重看一遍。平常有新的 port 才看，這裡是怕漏掉。
const lookAgain = 10 * time.Second

// owners 記住每個 port 是哪個程式開的。inode 是 port 的編號，關掉之前不會變。
// 要把這台電腦每個程式開的檔案都看過才查得出來，每秒都做的話很吃 CPU。
var owners struct {
	sync.Mutex
	at time.Time
	of map[string][]owner // 找不到的是空的，別的使用者的程式看不到
}

type owner struct {
	pid     int
	started int64
}

func Sockets() ([]Socket, error) {
	listening, err := listeners()
	if err != nil {
		return nil, err
	}
	owners.Lock()
	defer owners.Unlock()
	if !remembered(listening) {
		owners.of, owners.at = findOwners(listening), time.Now()
	}
	var out []Socket
	for inode, addr := range listening {
		for _, o := range owners.of[inode] {
			out = append(out, Socket{o.pid, addr})
		}
	}
	return out, nil
}

// Datagrams 是開著的 UDP port。很少問，不用記住上次的結果。
func Datagrams() ([]Socket, error) {
	open, err := readProc("07", "/proc/net/udp", "/proc/net/udp6")
	if err != nil {
		return nil, err
	}
	var out []Socket
	for inode, list := range findOwners(open) {
		for _, o := range list {
			out = append(out, Socket{o.pid, open[inode]})
		}
	}
	return out, nil
}

// listeners 是正在聽的 port，用 inode 找。
func listeners() (map[string]netip.AddrPort, error) {
	return readProc("0A", "/proc/net/tcp", "/proc/net/tcp6")
}

func readProc(state string, files ...string) (map[string]netip.AddrPort, error) {
	out := map[string]netip.AddrPort{}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue // 沒有開 IPv6
		}
		if err != nil {
			return nil, lang.T("無法查詢使用中的 port：{why}", err)
		}
		for line := range strings.Lines(string(b)) {
			f := strings.Fields(line)
			if len(f) < 10 || f[3] != state {
				continue
			}
			if addr, ok := parseProcAddr(f[1]); ok {
				out[f[9]] = addr
			}
		}
	}
	return out, nil
}

// remembered 是上次查的還能不能用：沒有新的 port，開 port 的程式也都還在。
func remembered(listening map[string]netip.AddrPort) bool {
	if time.Since(owners.at) > lookAgain {
		return false
	}
	for inode := range listening {
		list, known := owners.of[inode]
		if !known {
			return false
		}
		for _, o := range list {
			if at, alive := birthday(o.pid); !alive || at != o.started {
				return false
			}
		}
	}
	return true
}

func findOwners(listening map[string]netip.AddrPort) map[string][]owner {
	out := make(map[string][]owner, len(listening))
	for inode := range listening {
		out[inode] = nil
	}
	for _, pid := range pids() {
		folder := fmt.Sprintf("/proc/%d/fd", pid)
		fds, err := os.ReadDir(folder)
		if err != nil {
			continue // 別的使用者的程式
		}
		for _, fd := range fds {
			link, _ := os.Readlink(folder + "/" + fd.Name())
			inode, ok := strings.CutPrefix(link, "socket:[")
			inode = strings.TrimSuffix(inode, "]")
			if _, found := listening[inode]; !ok || !found {
				continue
			}
			if at, alive := birthday(pid); alive {
				out[inode] = append(out[inode], owner{pid, at})
			}
		}
	}
	return out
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
