package caddyfile

import (
	"regexp"
	"strings"
)

var plainRE = regexp.MustCompile(`^[A-Za-z0-9_.:/@%+=,*~?&!$^|;()'\[\]-]+$`)

// quote 把任意文字變成 Caddyfile 裡的一個參數。使用者填什麼，Caddy 讀到的就要是什麼。
func quote(s string) string {
	switch {
	case plainRE.MatchString(s):
		return s
	case !strings.Contains(s, "`"):
		return "`" + s + "`"
	case !strings.ContainsAny(s, `"\`):
		return `"` + s + `"`
	}
	// 反引號和雙引號都出現時，兩種引號都包不住，只能用 heredoc。
	marker := "DEVDOMAIN"
	for strings.Contains(s, marker) {
		marker += "_"
	}
	return "<<" + marker + "\n" + s + "\n" + marker
}
