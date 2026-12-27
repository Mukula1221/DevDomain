package tray

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"devdomain/internal/host/scan"
)

var initializeCOM = syscall.NewLazyDLL("ole32.dll").NewProc("CoInitializeEx")

// Open 用預設的程式打開網址或資料夾。
func Open(target string) error {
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
		const apartment, disableDDE, showNormal = 0x2, 0x4, 1
		initializeCOM.Call(0, apartment|disableDDE)
		verb, _ := syscall.UTF16PtrFromString("open")
		file, err := syscall.UTF16PtrFromString(target)
		if err != nil {
			done <- err
			return
		}
		if got, _, err := shellExecute.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), 0, 0, showNormal); got <= 32 {
			done <- fmt.Errorf("打不開 %s：%w", target, err)
			return
		}
		done <- nil
	}()
	return <-done
}
