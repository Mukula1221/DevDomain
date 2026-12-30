package wsl

import (
	"syscall"
	"unsafe"
)

const lxss = `Software\Microsoft\Windows\CurrentVersion\Lxss`

// Installed 是裝了哪些 WSL。從登錄檔讀，沒有裝 WSL 的電腦執行 wsl.exe 會問要不要安裝。
func Installed() (out []string) {
	path, _ := syscall.UTF16PtrFromString(lxss)
	var root syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, path, 0, syscall.KEY_READ, &root) != nil {
		return nil
	}
	defer syscall.RegCloseKey(root)
	for i := uint32(0); ; i++ {
		buf := make([]uint16, 256)
		n := uint32(len(buf))
		if syscall.RegEnumKeyEx(root, i, &buf[0], &n, nil, nil, nil, nil) != nil {
			return out
		}
		var one syscall.Handle
		if syscall.RegOpenKeyEx(root, &buf[0], 0, syscall.KEY_READ, &one) != nil {
			continue
		}
		name, version := text(one, "DistributionName"), number(one, "Version")
		syscall.RegCloseKey(one)
		if version != 1 && ours(name) { // 第一版的 WSL 跑不了 docker
			out = append(out, name)
		}
	}
}

func value(key syscall.Handle, name string, into *byte, size uint32) (kind, got uint32, ok bool) {
	p, _ := syscall.UTF16PtrFromString(name)
	got = size
	err := syscall.RegQueryValueEx(key, p, nil, &kind, into, &got)
	return kind, got, err == nil
}

func text(key syscall.Handle, name string) string {
	buf := make([]uint16, 256)
	if kind, _, ok := value(key, name, (*byte)(unsafe.Pointer(&buf[0])), uint32(len(buf)*2)); !ok || kind != syscall.REG_SZ {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

func number(key syscall.Handle, name string) uint32 {
	var n uint32
	if kind, _, ok := value(key, name, (*byte)(unsafe.Pointer(&n)), 4); !ok || kind != syscall.REG_DWORD {
		return 0
	}
	return n
}
