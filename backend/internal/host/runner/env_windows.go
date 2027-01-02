package runner

import (
	"syscall"
	"unsafe"

	"devdomain/internal/host/scan"
	"devdomain/lang"
)

var (
	userenv      = syscall.NewLazyDLL(scan.SystemFile("userenv.dll"))
	createBlock  = userenv.NewProc("CreateEnvironmentBlock")
	destroyBlock = userenv.NewProc("DestroyEnvironmentBlock")
)

// Environment 是啟動 server 時原本的環境變數，跟從檔案總管打開程式一樣。不沿用執行 devdomain up 的終端機。
// 從編輯器或 AI 工具的終端機執行時，會多帶幾十個變數，裡面可能有 token。
func Environment() ([]string, error) {
	process, err := syscall.GetCurrentProcess()
	if err != nil {
		return nil, err
	}
	var token syscall.Token
	if err := syscall.OpenProcessToken(process, syscall.TOKEN_QUERY|syscall.TOKEN_DUPLICATE, &token); err != nil {
		return nil, lang.T("無法讀取環境變數：{why}", err)
	}
	defer token.Close()
	var block *uint16
	if ok, _, err := createBlock.Call(uintptr(unsafe.Pointer(&block)), uintptr(token), 0); ok == 0 {
		return nil, lang.T("無法讀取環境變數：{why}", err)
	}
	defer destroyBlock.Call(uintptr(unsafe.Pointer(block)))
	var out []string
	for at := block; *at != 0; { // 一個接一個，每個用 0 結尾，最後再多一個 0
		n := 0
		for *(*uint16)(unsafe.Add(unsafe.Pointer(at), n*2)) != 0 {
			n++
		}
		out = append(out, syscall.UTF16ToString(unsafe.Slice(at, n)))
		at = (*uint16)(unsafe.Add(unsafe.Pointer(at), (n+1)*2))
	}
	return out, nil
}
