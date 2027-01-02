package runner

import (
	"strings"
	"syscall"
)

// Quote 讓 cmd 把一個參數原封不動交給程式。
func Quote(arg string) string {
	out := syscall.EscapeArg(arg)
	if out == arg && strings.ContainsAny(arg, "&|<>^()%!,;") {
		return `"` + arg + `"`
	}
	return out
}
