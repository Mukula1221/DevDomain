package caddyfile

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"devdomain/internal/config"
)

// byOrder 是規則先看哪一條：路徑長的先，一樣長的先看條件多的。
func byOrder(a, b config.Rule) int {
	exact := func(r config.Rule) int {
		if r.Exact {
			return 1
		}
		return 0
	}
	return cmp.Or(cmp.Compare(len(b.Path), len(a.Path)), exact(b)-exact(a), len(b.When)-len(a.When))
}

// renderMatch 寫這條規則什麼時候算數。
func renderMatch(w *writer, name string, r config.Rule) {
	path := ""
	switch {
	case r.Exact:
		path = "path " + quote(r.Path)
	case !r.Whole():
		path = "path " + quote(r.Path) + " " + quote(r.Path+"/*")
	}
	if len(r.When) == 0 {
		w.p("@%s %s", name, path)
		return
	}
	w.p("@%s {", name)
	if path != "" {
		w.p("%s", path)
	}
	for _, c := range r.When {
		renderCondition(w, c)
	}
	w.p("}")
}

// renderCondition 寫一個條件。每一個都包在 not 裡面：同一種條件寫兩次時，Caddy 有的當成「都要符合」、有的當成「符合一個就好」，
// 只有好幾個 not 一定是都要符合。
func renderCondition(w *writer, c config.Condition) {
	yes, line := c.Op != config.OpNot && c.Op != config.OpMissing, ""
	is := func(pattern string) string {
		return "vars_regexp {http.request." + map[string]string{config.KindHeader: "header.", config.KindQuery: "uri.query.", config.KindCookie: "cookie."}[c.Kind] + c.Name + "} " + quote(pattern)
	}
	switch {
	case c.Kind == config.KindMethod:
		line = "method " + strings.Join(c.Methods(), " ")
	case c.Op == config.OpExists || c.Op == config.OpMissing:
		switch c.Kind {
		case config.KindHeader:
			line = "header " + c.Name + " *"
		case config.KindQuery:
			line = "query " + quote(c.Name+"=*")
		default:
			line = "header_regexp Cookie " + quote(`(?:^|;\s*)`+regexp.QuoteMeta(c.Name)+"=")
		}
	case c.Op == config.OpMatch:
		line = is(c.Value)
	case c.Op == config.OpHas:
		line = is(regexp.QuoteMeta(c.Value))
	default:
		line = is("^(?:" + regexp.QuoteMeta(c.Value) + ")$")
	}
	w.p("not {")
	if yes {
		w.p("not {")
		w.p("%s", line)
		w.p("}")
	} else {
		w.p("%s", line)
	}
	w.p("}")
}

// renderPath 改寫要送出去的路徑。
func renderPath(w *writer, name string, r config.Rule) {
	switch {
	case r.StripPrefix && !r.Whole():
		if r.Type == config.TypeFiles && !r.Exact { // 結尾沒有 / 的話，頁面裡的相對位置會少一層
			w.p("@%s_bare path %s", name, quote(r.Path))
			w.p("redir @%s_bare %s 307", name, quote(r.Path+"/{?query}"))
		}
		w.p("uri strip_prefix %s", quote(r.Path))
	case r.Rewrite != "":
		from, to := "^"+regexp.QuoteMeta(strings.TrimSuffix(r.Path, "/")), strings.ReplaceAll(strings.TrimSuffix(r.Rewrite, "/"), "$", "$$")
		if r.Exact {
			w.p("uri path_regexp %s %s", quote("^"+regexp.QuoteMeta(r.Path)+"$"), quote(cmp.Or(to, "/")))
			return
		}
		w.p("uri path_regexp %s %s", quote(from+"(/|$)"), quote(to+"$1"))
	}
}

// ordered 是照先後排好的規則。
func ordered(rules []config.Rule) []config.Rule {
	out := slices.Clone(rules)
	slices.SortStableFunc(out, byOrder)
	return out
}
