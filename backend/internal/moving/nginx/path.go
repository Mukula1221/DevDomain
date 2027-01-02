package nginx

import (
	"regexp"
	"strings"
)

// change 是把路徑的開頭換成別的。跟 nginx 一樣用整串文字換，不分段落。
type change struct{ from, to string }

var (
	plainPath = `(/(?:[A-Za-z0-9_\-/~%]|\\[.\-])*)`
	placeRE   = regexp.MustCompile(`^\^` + plainPath + `(\(\.\*\)\$?|\.\*\$?|\(/\|\$\)|\(/\.\*\)\??\$?|\$)?$`)
	rewriteRE = regexp.MustCompile(`^\^` + plainPath + `?(\(\.\*\)|\(/\.\*\)|\(/\|\$\)\(\.\*\))\$?$`)
)

func unescape(text string) string { return strings.NewReplacer(`\.`, ".", `\-`, "-").Replace(text) }

// plainRegexp 是正規表示式其實只是在說「這個開頭」。
func plainRegexp(re string) (prefix string, exact, ok bool) {
	m := placeRE.FindStringSubmatch(re)
	if m == nil {
		return "", false, false
	}
	return unescape(m[1]), m[2] == "$", true
}

// plainRewrite 看得懂 ^/api/(.*)$ 換成 /$1 這一種。
func plainRewrite(re, to string) (c change, ok bool) {
	m := rewriteRE.FindStringSubmatch(re)
	if m == nil {
		return c, false
	}
	group := "$1"
	if strings.HasPrefix(m[2], "(/|$)") {
		group = "$2"
		m[1] += "/"
	}
	to = strings.TrimSuffix(strings.TrimSuffix(to, "?"), "$is_args$args")
	to, ok = strings.CutSuffix(to, group)
	return change{unescape(m[1]), to}, ok && !strings.Contains(to, "$")
}

// whole 是整個網址都算的正規表示式。
func whole(re string) bool {
	switch re {
	case "^", ".*", "(.*)", "^.*", "^.*$", "^(.*)$", "^(.*)", "^/(.*)$", "^/(.*)", "^/.*$", "^/":
		return true
	}
	return false
}

// tidy 是換成一段一段的。clean 是 false 時，nginx 會多送或少送一個 /。
func (c change) tidy() (from, to string, clean bool) {
	from, to = strings.TrimSuffix(c.from, "/"), strings.TrimSuffix(c.to, "/")
	return from, to, strings.HasSuffix(c.from, "/") == strings.HasSuffix(c.to, "/") || (c.to == "" && !strings.HasSuffix(c.from, "/"))
}
