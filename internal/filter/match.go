package filter

import (
	"net/url"
	"strings"
)

// pattern 是設定裡寫的一個路徑，整個都要符合。* 代表任何內容，寫了 ? 才會連後面的參數一起比。
type pattern struct {
	parts []string // 用 * 切開
	query bool
}

func newPattern(text string) pattern {
	path, query, asked := strings.Cut(text, "?")
	if plain, err := url.PathUnescape(path); err == nil { // 收到的路徑也解開了才比，貼上哪一種寫法都可以
		path = plain
	}
	if asked {
		path += "?" + query
	}
	return pattern{strings.Split(path, "*"), asked}
}

func (p pattern) match(u *url.URL) bool {
	text := u.Path
	if p.query {
		if u.RawQuery == "" && !u.ForceQuery {
			return false
		}
		text += "?" + u.RawQuery
	}
	first, last := p.parts[0], p.parts[len(p.parts)-1]
	if len(p.parts) == 1 {
		return text == first
	}
	rest, ok := strings.CutPrefix(text, first)
	if rest, ends := strings.CutSuffix(rest, last); ok && ends {
		for _, part := range p.parts[1 : len(p.parts)-1] {
			i := strings.Index(rest, part)
			if i < 0 {
				return false
			}
			rest = rest[i+len(part):]
		}
		return true
	}
	return false
}

// paths 是「只對哪些路徑」。跟路徑規則一樣，/api 包含底下的。沒有寫就是全部。
type paths []pattern

func newPaths(list []string) (out paths) {
	for _, text := range list {
		out = append(out, newPattern(text))
		if !strings.ContainsAny(text, "*?") {
			out = append(out, newPattern(strings.TrimSuffix(text, "/")+"/*"))
		}
	}
	return out
}

func (list paths) match(u *url.URL) bool {
	for _, p := range list {
		if p.match(u) {
			return true
		}
	}
	return len(list) == 0
}
