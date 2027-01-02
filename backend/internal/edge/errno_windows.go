package edge

import (
	"errors"
	"syscall"

	"devdomain/lang"
)

// syscall 裡 Unix 那幾個名稱在 Windows 上是假的，比對不到。
const (
	addressInUse      = syscall.Errno(10048)
	noPermission      = syscall.Errno(10013)
	connectionRefused = syscall.Errno(10061)
)

// dropped 是對方把連線切斷了。還有資料沒讀就關掉時，Windows 說的是 10053。
func dropped(err error) bool {
	return errors.Is(err, syscall.Errno(10054)) || errors.Is(err, syscall.Errno(10053))
}

// forbidden Hyper-V 和 WSL 會先保留一整段 port，沒有程式在用也開不了。
func forbidden(port int) *lang.Text {
	return lang.T("{port}已被 Windows 保留，請使用其他 port", port)
}
