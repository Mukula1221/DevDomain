//go:build unix

package edge

import (
	"errors"
	"syscall"

	"devdomain/lang"
)

const (
	addressInUse      = syscall.EADDRINUSE
	noPermission      = syscall.EACCES
	connectionRefused = syscall.ECONNREFUSED
)

// dropped 是對方把連線切斷了。
func dropped(err error) bool {
	return errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE)
}

func forbidden(port int) *lang.Text {
	return lang.T("沒有權限使用{port}，1024 以下的 port 需要系統管理員權限", port)
}
