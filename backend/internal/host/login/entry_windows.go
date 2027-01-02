package login

import (
	"syscall"
	"unsafe"

	"devdomain/internal/host/runner"
	"devdomain/internal/host/scan"
)

// Supported 是這個系統能不能用。
const Supported = true

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

var (
	advapi32     = syscall.NewLazyDLL(scan.SystemFile("advapi32.dll"))
	regCreateKey = advapi32.NewProc("RegCreateKeyExW")
	regSetValue  = advapi32.NewProc("RegSetValueExW")
	regDelete    = advapi32.NewProc("RegDeleteValueW")
)

// hidden 是不跳出黑色視窗的寫法。
func hidden(host string) string {
	return runner.Quote(scan.SystemFile("conhost.exe")) + " --headless " + runner.Quote(host)
}

func (e Entry) open() (key syscall.Handle, err error) {
	path := e.Key
	if path == "" {
		path = runKey
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	if code, _, _ := regCreateKey.Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(p)), 0, 0, 0, syscall.KEY_READ|syscall.KEY_WRITE, 0, uintptr(unsafe.Pointer(&key)), 0); code != 0 {
		return 0, syscall.Errno(code)
	}
	return key, nil
}

// On 是現在有沒有打開。使用者可能在別的地方拿掉，所以每次都看。
func (e Entry) On() bool {
	key, err := e.open()
	if err != nil {
		return false
	}
	defer syscall.RegCloseKey(key)
	name, _ := syscall.UTF16PtrFromString(e.Name)
	return syscall.RegQueryValueEx(key, name, nil, nil, nil, nil) == nil
}

func (e Entry) Set(on bool) error {
	key, err := e.open()
	if err != nil {
		return err
	}
	defer syscall.RegCloseKey(key)
	name, err := syscall.UTF16PtrFromString(e.Name)
	if err != nil {
		return err
	}
	if !on {
		if code, _, _ := regDelete.Call(uintptr(key), uintptr(unsafe.Pointer(name))); code != 0 && syscall.Errno(code) != syscall.ERROR_FILE_NOT_FOUND {
			return syscall.Errno(code)
		}
		return nil
	}
	line, err := syscall.UTF16FromString(e.Line)
	if err != nil {
		return err
	}
	if code, _, _ := regSetValue.Call(uintptr(key), uintptr(unsafe.Pointer(name)), 0, syscall.REG_SZ, uintptr(unsafe.Pointer(&line[0])), uintptr(len(line)*2)); code != 0 {
		return syscall.Errno(code)
	}
	return nil
}
