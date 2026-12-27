package project

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// 網址一段最多 63 個字，專案和 worktree 的名稱會接在一起，所以各留 30。
const maxSlug = 30

var notAllowed = regexp.MustCompile(`[^a-z0-9]+`)

// Slug 把名稱換成可以放進網址的寫法。
func Slug(name string) string {
	s := strings.Trim(notAllowed.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(s) > maxSlug {
		s = strings.Trim(s[:maxSlug], "-")
	}
	if s == "" {
		return "project"
	}
	return s
}

// Label 替專案裡不是主要的 server 取名稱。只有一個時叫 api，有好幾個時用資料夾名稱裡不一樣的部分。
func Label(server string, others []string) string {
	if len(others) == 0 {
		return "api"
	}
	words := func(server string) []string { return strings.Split(Slug(path.Base(server)), "-") }
	shared := map[string]bool{}
	for _, other := range others {
		for _, w := range words(other) {
			shared[w] = true
		}
	}
	own := slices.DeleteFunc(words(server), func(w string) bool { return shared[w] })
	if len(own) == 0 {
		return Slug(path.Base(server))
	}
	return strings.Join(own, "-")
}
