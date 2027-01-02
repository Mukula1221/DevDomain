//go:build unix

package runner

import (
	"os"
	"slices"
	"strings"
)

// Environment 是啟動 server 時原本的環境變數，沿用執行 devdomain up 的終端機。使用者裝的工具常常只在那裡才找得到。
func Environment() ([]string, error) {
	return slices.DeleteFunc(os.Environ(), func(s string) bool { return strings.HasPrefix(s, "DEVDOMAIN_") }), nil
}
