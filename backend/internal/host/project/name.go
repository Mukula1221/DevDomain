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

// Label 替 server 取網域前面那一段，用資料夾名稱裡看得出差別的部分：shop 專案的 Shop.Jobs 是 jobs。
// others 是專案裡的其他 server。
func Label(server, project string, others []string) string {
	base := func(server string) string {
		if server == "." {
			return Slug(project)
		}
		return Slug(path.Base(server))
	}
	taken := map[string]bool{}
	for _, other := range others {
		for _, w := range strings.Split(base(other), "-") {
			taken[w] = true
		}
	}
	own := strings.Split(base(server), "-")
	if slices.Contains(own, "api") && !taken["api"] {
		return "api" // Shop.Control.Api 這種長的名稱，叫 api 最好認
	}
	name := Slug(project)
	taken[strings.ReplaceAll(name, "-", "")] = true // order-desk 專案的 OrderDesk.Worker
	for _, w := range strings.Split(name, "-") {
		taken[w] = true
	}
	if own = slices.DeleteFunc(own, func(w string) bool { return taken[w] }); len(own) == 0 {
		return base(server)
	}
	return strings.Join(own, "-")
}
