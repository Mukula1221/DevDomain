package filesys

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

var getDiskFreeSpaceEx = kernel32.NewProc("GetDiskFreeSpaceExW")

// DiskOf 看 folder 在的那個磁碟還剩多少。folder 要已經存在，相對路徑也可以。
func DiskOf(folder string) (Disk, error) {
	full, err := filepath.Abs(folder) // 相對路徑看不出是哪一個磁碟
	if err != nil {
		return Disk{}, err
	}
	path, err := syscall.UTF16PtrFromString(full)
	if err != nil {
		return Disk{}, &os.PathError{Op: "GetDiskFreeSpaceEx", Path: folder, Err: err}
	}
	d := Disk{Name: filepath.VolumeName(full)}
	if ok, _, err := getDiskFreeSpaceEx.Call(uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(&d.Free)), uintptr(unsafe.Pointer(&d.Total)), 0); ok == 0 {
		return Disk{}, &os.PathError{Op: "GetDiskFreeSpaceEx", Path: folder, Err: err}
	}
	return d, nil
}
