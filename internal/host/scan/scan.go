// Package scan 查這台電腦上哪些 port 開著、是哪個程式開的。
package scan

import (
	"net/netip"

	"devdomain/lang"
)

// Socket 是一個正在聽的 port。
type Socket struct {
	PID  int
	Addr netip.AddrPort
}

// Process 是開了 port 的程式。PID 會重複使用，要連 Started 一起比才認得出是同一個。
type Process struct {
	PID, Parent int
	Started     int64
	Name        string // 執行檔名稱，不含 .exe
	Command     string
	Folder      string // 工作資料夾。沒有權限讀的時候是空白
}

// ErrGone 代表程式已經結束。
var ErrGone = lang.T("程式已經結束")
