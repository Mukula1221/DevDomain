package tray

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"devdomain/internal/host/scan"
	"devdomain/lang"
)

const apartment, disableDDE = 0x2, 0x4 // 給 initializeCOM 用的

var (
	sendInput       = user32.NewProc("SendInput")
	allowForeground = user32.NewProc("AllowSetForegroundWindow")
)

// yieldFront 讓接下來打開的視窗可以出現在瀏覽器前面。
//
// 使用者剛在瀏覽器按過東西，Windows 只讓最後收到輸入的程式決定哪個視窗在最前面，背景程式打開的會被蓋住。
// 所以先送一個空的滑鼠事件，自己變成最後收到輸入的，再讓給別的程式。空的事件不會移動滑鼠，也不會按到東西。
// 沒有成功的話，視窗只是跟以前一樣開在後面。
func yieldFront() {
	const anyone = 0xffffffff
	empty := struct {
		kind, _           uint32
		dx, dy            int32
		data, flags, time uint32
		_                 uint32
		extra             uintptr
	}{}
	sendInput.Call(1, uintptr(unsafe.Pointer(&empty)), unsafe.Sizeof(empty))
	allowForeground.Call(anyone)
}

// Open 用預設的程式打開網址或資料夾。
func Open(target string) error {
	yieldFront()
	if scan.Elevated() { // 交給檔案總管開，瀏覽器才不會也有系統管理員權限
		cmd := exec.Command(filepath.Join(scan.SystemFile(".."), "explorer.exe"), target)
		if err := cmd.Start(); err != nil {
			return err
		}
		go cmd.Wait()
		return nil
	}
	done := make(chan error)
	go func() {
		runtime.LockOSThread() // 結束時不放開，Go 就會把這條執行緒收掉
		const showNormal = 1
		initializeCOM.Call(0, apartment|disableDDE)
		verb, _ := syscall.UTF16PtrFromString("open")
		file, err := syscall.UTF16PtrFromString(target)
		if err != nil {
			done <- err
			return
		}
		if got, _, err := shellExecute.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), 0, 0, showNormal); got <= 32 {
			done <- lang.T("無法開啟{target}：{why}", target, err)
			return
		}
		done <- nil
	}()
	return <-done
}
