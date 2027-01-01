package storage

import (
	"path/filepath"
	"syscall"
	"unsafe"
)

var diskFree = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")

// DiskOf 看這個資料夾在的磁碟。
func DiskOf(folder string) (Disk, error) {
	path, err := syscall.UTF16PtrFromString(folder)
	if err != nil {
		return Disk{}, err
	}
	d := Disk{Name: filepath.VolumeName(folder)}
	if ok, _, err := diskFree.Call(uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(&d.Free)), uintptr(unsafe.Pointer(&d.Total)), 0); ok == 0 {
		return Disk{}, err
	}
	return d, nil
}
