package lang

import (
	"strings"
	"syscall"
	"unsafe"
)

var preferredLanguages = syscall.NewLazyDLL("kernel32.dll").NewProc("GetUserPreferredUILanguages")

// System 是 Windows 的顯示語言。問不到是空白。
func System() Code {
	const byName = 8 // 回答 zh-TW 這種名稱，不是編號
	var count, size uint32
	if ok, _, _ := preferredLanguages.Call(byName, uintptr(unsafe.Pointer(&count)), 0, uintptr(unsafe.Pointer(&size))); ok == 0 || size == 0 {
		return ""
	}
	buf := make([]uint16, size)
	if ok, _, _ := preferredLanguages.Call(byName, uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); ok == 0 {
		return ""
	}
	var all []string
	for name := range strings.SplitSeq(string(utf16Text(buf)), "\x00") { // 一個接一個，中間用 0 隔開
		if name != "" {
			all = append(all, name)
		}
	}
	if len(all) == 0 {
		return ""
	}
	return Pick(all...)
}

// utf16Text 語言的名稱只有英文、數字和 -，直接換就好。
func utf16Text(buf []uint16) []byte {
	out := make([]byte, len(buf))
	for i, c := range buf {
		out[i] = byte(c)
	}
	return out
}
