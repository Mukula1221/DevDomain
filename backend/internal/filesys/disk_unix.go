//go:build unix

package filesys

import (
	"os"
	"syscall"
)

// DiskOf 看 folder 在的那個磁碟還剩多少。folder 要已經存在，相對路徑也可以。
func DiskOf(folder string) (Disk, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(folder, &s); err != nil {
		return Disk{}, &os.PathError{Op: "statfs", Path: folder, Err: err}
	}
	unit := int64(s.Bsize)
	return Disk{Free: int64(s.Bavail) * unit, Total: int64(s.Blocks) * unit}, nil
}
