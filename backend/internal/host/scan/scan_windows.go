package scan

import (
	"context"
	"encoding/binary"
	"net/netip"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"devdomain/lang"
)

const (
	processTerminate        = 0x0001
	processReadMemory       = 0x0010
	processQueryLimited     = 0x1000
	tcpTableOwnerPIDListen  = 3
	udpTableOwnerPID        = 1
	processBasicInformation = 0
	processCommandLine      = 60
	stillActive             = 259
)

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	ntdll            = syscall.NewLazyDLL("ntdll.dll")
	readMemory       = kernel32.NewProc("ReadProcessMemory")
	imageName        = kernel32.NewProc("QueryFullProcessImageNameW")
	systemDirectory  = kernel32.NewProc("GetSystemDirectoryW")
	queryInformation = ntdll.NewProc("NtQueryInformationProcess")
	iphelper         = syscall.NewLazyDLL(SystemFile("iphlpapi.dll"))
	tcpTable         = iphelper.NewProc("GetExtendedTcpTable")
	udpTable         = iphelper.NewProc("GetExtendedUdpTable")
)

// SystemFile 是 Windows 自己的檔案的完整路徑。
// 只寫名稱的話，Windows 會先找執行檔旁邊的，可能載到別人放的。
func SystemFile(name string) string {
	buf := make([]uint16, syscall.MAX_PATH)
	n, _, _ := systemDirectory.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return filepath.Join(syscall.UTF16ToString(buf[:n]), name)
}

// layout 是系統給的表格長什麼樣子：一列多長，位址、port 和 PID 從第幾個 byte 開始。
type layout struct{ size, addr, port, pid int }

func Sockets() ([]Socket, error) {
	return readSockets(tcpTable, tcpTableOwnerPIDListen, layout{24, 4, 8, 20}, layout{56, 0, 20, 52})
}

// Datagrams 是開著的 UDP port。
func Datagrams() ([]Socket, error) {
	return readSockets(udpTable, udpTableOwnerPID, layout{12, 0, 4, 8}, layout{28, 0, 20, 24})
}

func readSockets(from *syscall.LazyProc, class uintptr, four, six layout) (out []Socket, err error) {
	add := func(row []byte, l layout, ip netip.Addr) {
		out = append(out, Socket{int(binary.LittleEndian.Uint32(row[l.pid:])), netip.AddrPortFrom(ip, binary.BigEndian.Uint16(row[l.port:]))})
	}
	v4, err := readTable(from, syscall.AF_INET, class)
	if err != nil {
		return nil, err
	}
	for row := range rows(v4, four.size) {
		add(row, four, netip.AddrFrom4([4]byte(row[four.addr:])))
	}
	v6, err := readTable(from, syscall.AF_INET6, class)
	if err != nil {
		return nil, err
	}
	for row := range rows(v6, six.size) {
		add(row, six, netip.AddrFrom16([16]byte(row[six.addr:])))
	}
	return out, nil
}

func readTable(from *syscall.LazyProc, family, class uintptr) ([]byte, error) {
	size := uint32(16 << 10)
	for range 5 { // 查大小和真的讀之間，可能又多了新的連線
		buf := make([]byte, size)
		code, _, _ := from.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, family, class, 0)
		switch syscall.Errno(code) {
		case 0:
			return buf, nil
		case syscall.ERROR_INSUFFICIENT_BUFFER:
			size += 4 << 10
		default:
			return nil, lang.T("無法查詢使用中的 port：{why}", syscall.Errno(code))
		}
	}
	return nil, lang.T("無法查詢使用中的 port：內容持續變動")
}

func rows(table []byte, size int) func(func([]byte) bool) {
	return func(yield func([]byte) bool) {
		for i := range int(binary.LittleEndian.Uint32(table)) {
			if !yield(table[4+i*size : 4+(i+1)*size]) {
				return
			}
		}
	}
}

func Inspect(pid int) (Process, error) {
	h, err := syscall.OpenProcess(processQueryLimited|processReadMemory, false, uint32(pid))
	readable := err == nil
	if !readable {
		// 對方是用系統管理員身分開的，只查得到指令，查不到資料夾
		if h, err = syscall.OpenProcess(processQueryLimited, false, uint32(pid)); err != nil {
			return Process{}, lang.T("無法查詢程式{pid}：{why}", pid, err)
		}
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil || code != stillActive {
		return Process{}, ErrGone
	}
	p := Process{PID: pid, Name: name(h), Command: command(h)}
	if p.Started, err = started(h); err != nil {
		return Process{}, err
	}
	if peb, parent, ok := basics(h); ok {
		p.Parent = parent
		if readable {
			p.Folder = folder(h, peb)
		}
	}
	return p, nil
}

func basics(h syscall.Handle) (peb uintptr, parent int, ok bool) {
	var basic [6]uintptr // 第 2 個是 PEB 的位址，第 6 個是上層程式的 PID
	status, _, _ := queryInformation.Call(uintptr(h), processBasicInformation, uintptr(unsafe.Pointer(&basic)), unsafe.Sizeof(basic), 0)
	return basic[1], int(basic[5]), status == 0
}

func parentOf(pid int) (int, bool) {
	h, err := syscall.OpenProcess(processQueryLimited, false, uint32(pid))
	if err != nil {
		return 0, false
	}
	defer syscall.CloseHandle(h)
	_, parent, ok := basics(h)
	return parent, ok
}

func started(h syscall.Handle) (int64, error) {
	var created, exited, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return 0, err
	}
	return created.Nanoseconds(), nil
}

func name(h syscall.Handle) string {
	buf := make([]uint16, 32<<10)
	n := uint32(len(buf))
	if ok, _, _ := imageName.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); ok == 0 {
		return ""
	}
	base := filepath.Base(syscall.UTF16ToString(buf[:n]))
	if ext := filepath.Ext(base); strings.EqualFold(ext, ".exe") {
		base = strings.TrimSuffix(base, ext)
	}
	return base
}

func command(h syscall.Handle) string {
	var size uint32
	queryInformation.Call(uintptr(h), processCommandLine, 0, 0, uintptr(unsafe.Pointer(&size)))
	if size < 16 {
		return ""
	}
	buf := make([]byte, size)
	if status, _, _ := queryInformation.Call(uintptr(h), processCommandLine, uintptr(unsafe.Pointer(&buf[0])), uintptr(size), uintptr(unsafe.Pointer(&size))); status != 0 {
		return ""
	}
	return wide(buf[16:min(len(buf), 16+int(binary.LittleEndian.Uint16(buf)))])
}

// folder 從對方的記憶體讀工作資料夾。Windows 沒有查別的程式工作資料夾的函式。
// 位置是 64 位元 Windows 固定的：PEB+0x20 是參數區塊，參數區塊+0x38 是資料夾字串。
func folder(h syscall.Handle, peb uintptr) string {
	pointer, ok := read(h, peb+0x20, 8)
	if !ok {
		return ""
	}
	text, ok := read(h, uintptr(binary.LittleEndian.Uint64(pointer))+0x38, 16)
	if !ok {
		return ""
	}
	path, ok := read(h, uintptr(binary.LittleEndian.Uint64(text[8:])), int(binary.LittleEndian.Uint16(text)))
	if !ok {
		return ""
	}
	return filepath.Clean(wide(path))
}

func read(h syscall.Handle, at uintptr, size int) ([]byte, bool) {
	if size == 0 {
		return nil, false
	}
	buf := make([]byte, size)
	var n uintptr
	ok, _, _ := readMemory.Call(uintptr(h), at, uintptr(unsafe.Pointer(&buf[0])), uintptr(size), uintptr(unsafe.Pointer(&n)))
	return buf, ok != 0 && n == uintptr(size)
}

func wide(b []byte) string {
	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(b[i*2:])
	}
	return string(utf16.Decode(units))
}

// WaitExit 等到程式結束或 ctx 結束。
func WaitExit(ctx context.Context, p Process) {
	h, err := syscall.OpenProcess(syscall.SYNCHRONIZE|processQueryLimited, false, uint32(p.PID))
	if err != nil {
		return
	}
	defer syscall.CloseHandle(h)
	if at, err := started(h); err != nil || (p.Started != 0 && at != p.Started) {
		return // PID 已經給別的程式用了
	}
	for ctx.Err() == nil {
		if event, _ := syscall.WaitForSingleObject(h, 250); event != syscall.WAIT_TIMEOUT {
			return
		}
	}
}

// Kill 停掉程式和它開的所有程式。先停最上層的，不然有些工具會把底下的再開起來。
func Kill(pid int) error {
	targets := append([]int{pid}, descendants(pid)...)
	var first error
	for i, id := range targets {
		h, err := syscall.OpenProcess(processTerminate|syscall.SYNCHRONIZE, false, uint32(id))
		if err == nil {
			if err = syscall.TerminateProcess(h, 1); err == nil {
				syscall.WaitForSingleObject(h, 3000) // 送出之後不會馬上結束，等到真的停了再回來
			}
			syscall.CloseHandle(h)
		}
		if err != nil && i == 0 {
			first = lang.T("無法停止程式{id}：{why}", id, err)
		}
	}
	return first
}

func descendants(pid int) []int {
	snapshot, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer syscall.CloseHandle(snapshot)
	children := map[int][]int{}
	entry := syscall.ProcessEntry32{Size: uint32(unsafe.Sizeof(syscall.ProcessEntry32{}))}
	for err = syscall.Process32First(snapshot, &entry); err == nil; err = syscall.Process32Next(snapshot, &entry) {
		children[int(entry.ParentProcessID)] = append(children[int(entry.ParentProcessID)], int(entry.ProcessID))
	}
	return walk(pid, children, birthday)
}

func birthday(pid int) (int64, bool) {
	h, err := syscall.OpenProcess(processQueryLimited, false, uint32(pid))
	if err != nil {
		return 0, false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil || code != stillActive {
		return 0, false // 還有別的程式拿著它的代號時，結束了也查得到
	}
	at, err := started(h)
	return at, err == nil
}

// Elevated 是目前有沒有用系統管理員身分執行。
func Elevated() bool {
	token, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return false
	}
	defer token.Close()
	var elevated, n uint32
	const tokenElevation = 20
	err = syscall.GetTokenInformation(token, tokenElevation, (*byte)(unsafe.Pointer(&elevated)), 4, &n)
	return err == nil && elevated != 0
}

// Born 跟 Started 一樣。macOS 上兩個才不同。
func Born(pid int) (int64, bool) { return Started(pid) }

// Started 是程式開始的時間，用來分辨 PID 是不是已經換了別的程式。
func Started(pid int) (int64, bool) { return birthday(pid) }
