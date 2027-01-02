//go:build !windows

package lang

import "os"

// System 是系統的語言。沒有設定時是空白。
func System() Code {
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(name); v != "" {
			return Pick(v) // C 和 POSIX 是英文
		}
	}
	return ""
}
