//go:build unix

package runner

import (
	"regexp"
	"strings"
)

var plainArg = regexp.MustCompile(`^[\w@%+=:,./-]+$`)

// Quote 讓 sh 把一個參數原封不動交給程式。
func Quote(arg string) string {
	if plainArg.MatchString(arg) {
		return arg
	}
	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}
