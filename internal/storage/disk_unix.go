//go:build !windows

package storage

import "syscall"

// DiskOf 看這個資料夾在的磁碟。
func DiskOf(folder string) (Disk, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(folder, &s); err != nil {
		return Disk{}, err
	}
	unit := int64(s.Bsize)
	return Disk{Free: int64(s.Bavail) * unit, Total: int64(s.Blocks) * unit}, nil
}
