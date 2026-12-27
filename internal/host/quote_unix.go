//go:build unix

package host

import (
	"regexp"
	"strings"
)

var plainArg = regexp.MustCompile(`^[\w@%+=:,./-]+$`)

// quote 讓 sh 把一個參數原封不動交給程式。
func quote(arg string) string {
	if plainArg.MatchString(arg) {
		return arg
	}
	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}
