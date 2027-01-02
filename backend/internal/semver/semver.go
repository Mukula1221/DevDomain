// Package semver 比較版本號。
package semver

import (
	"regexp"
	"strconv"
)

var stable = regexp.MustCompile(`^(v?)([0-9]{1,6})\.([0-9]{1,6})\.([0-9]{1,6})$`)

// Stable 是不是穩定版的版本號，前面有沒有 v 都可以。測試版（例如 1.2.0-beta.1）不算。
func Stable(version string) bool { return stable.MatchString(version) }

// Newer 看 a 是不是比 b 新的穩定版。兩個的寫法要一樣，一個有 v 一個沒有的不比。
func Newer(a, b string) bool {
	pa, pb := stable.FindStringSubmatch(a), stable.FindStringSubmatch(b)
	if pa == nil || pb == nil || pa[1] != pb[1] {
		return false
	}
	for i := 2; i <= 4; i++ {
		na, _ := strconv.Atoi(pa[i])
		nb, _ := strconv.Atoi(pb[i])
		if na != nb {
			return na > nb
		}
	}
	return false
}
