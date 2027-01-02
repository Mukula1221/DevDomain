package nginx

import (
	"cmp"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"devdomain/internal/config"
	"devdomain/internal/moving"
	"devdomain/lang"
)

// login 是帳號不知道叫什麼時先填的。密碼是空的，加進來會先暫停。
const login = "admin"

// finish 把一個 server 區塊換成一個網域。
func (b *builder) finish() {
	site := &b.found.Site
	b.found.Names = append(b.found.Names, b.names...)
	site.Domains = b.r.names.Names(b.names)
	site.Action, site.Options.HTTPS = b.main.Action, b.https
	b.errorPages()
	did := append([]does{b.main}, b.rules()...)
	b.options(did)
	b.prefix()
	b.r.sweep(b.scope, func(l moving.Left) { b.found.Left = append(b.found.Left, l) })
	for _, p := range b.places {
		if p.byRegexp() && !p.done && p.at == "" {
			b.leave(p.d, byRegexp) // 裡面的就不用再一條一條說
			continue
		}
		b.r.sweep(p.scope, func(l moving.Left) { b.found.Left = append(b.found.Left, l) })
		for _, d := range p.scope.own("if") {
			b.leave(d, noSuch)
		}
	}
}

// rules 是整個網域以外的路徑。
func (b *builder) rules() (out []does) {
	site := &b.found.Site
	for _, p := range b.places {
		if p.done || p.kind == "@" || p.at == "" || b.dropped[p.at] && p.exact {
			continue
		}
		if len(p.scope.own("internal")) > 0 && !slices.ContainsFunc(site.Options.ErrorPages, func(e config.ErrorPage) bool { return e.Path == p.at }) {
			b.leave(p.scope.own("internal")[0], noSuch)
			continue
		}
		if first := b.before(p); first != nil {
			b.leave(p.d, lang.T("第{line}行會優先符合，這一段不會生效", first.d.line))
			continue
		}
		got := b.resolve(p)
		if !got.ok {
			continue
		}
		out = append(out, got)
		if got.change == (change{}) && reflect.DeepEqual(got.Action, b.main.Action) { // 跟整個網域一樣，不用另外一條
			continue
		}
		r := moving.NewRule(p.at)
		r.Action, r.Exact = got.Action, p.exact
		b.rewrite(&r, got)
		if i := slices.IndexFunc(site.Rules, func(x config.Rule) bool { return x.Path == r.Path && x.Exact == r.Exact }); i >= 0 {
			// /api 和 /api/ 都寫的話，沒有斜線的只剩剛好那個路徑
			if strings.HasSuffix(p.at, "/") {
				site.Rules[i].Exact = true
			} else {
				r.Exact = true
			}
		}
		site.Rules = append(site.Rules, r)
	}
	return out
}

// before 是 nginx 會先用哪一個：正規表示式比一般的路徑優先，先寫的比後寫的優先。
func (b *builder) before(p *place) *place {
	if p.kind == "=" || p.kind == "^~" {
		return nil
	}
	for _, x := range b.places {
		if x == p {
			if p.byRegexp() {
				return nil
			}
			continue
		}
		if x.byRegexp() && !x.exact && x.at != "" && x.at != "/" && strings.HasPrefix(p.at, x.at) && !x.done {
			return x
		}
	}
	return nil
}

// rewrite 是送出去的路徑要換成什麼。
func (b *builder) rewrite(r *config.Rule, got does) {
	if got.from == got.to {
		return
	}
	from, to, clean := got.tidy()
	switch {
	case r.Exact:
		r.Rewrite = cmp.Or(got.to, "/")
		return
	case cmp.Or(from, "/") != r.Path:
		b.leave(got.by, byRegexp)
		return
	case to == "":
		r.StripPrefix = true
	default:
		r.Rewrite = to
	}
	if !clean {
		b.leave(got.by, lang.T("nginx 會送出{nginx}，這裡送出{here}", got.to+strings.TrimPrefix(r.Path+"/x", got.from), to+"/x"))
	}
}

// prefix 是整個網域都多加一段路徑，例如 proxy_pass http://localhost:3000/app/。
func (b *builder) prefix() {
	if b.main.from == b.main.to || !b.main.Dials() {
		return
	}
	from, to, clean := b.main.tidy()
	site := &b.found.Site
	if from != "" || !clean || slices.ContainsFunc(site.Rules, func(r config.Rule) bool { return r.Path == to || strings.HasPrefix(r.Path, to+"/") }) {
		b.leave(b.main.by, noSuch)
		return
	}
	if len(site.Rules) == 0 {
		site.Options.Custom = "rewrite * " + to + "{uri}"
		return
	}
	paths := []string{}
	for _, r := range site.Rules {
		paths = append(paths, r.Path)
		if !r.Exact {
			paths = append(paths, r.Path+"/*")
		}
	}
	site.Options.Custom = "@rest not path " + strings.Join(paths, " ") + "\nrewrite @rest " + to + "{uri}"
}

// options 是整個網域一起的設定。nginx 可以每個路徑分開寫，這裡用第一個，不一樣的說出來。
func (b *builder) options(did []does) {
	o := &b.found.Site.Options
	var first *does
	said := false
	for i := range did {
		if d := &did[i]; d.Dials() {
			if first == nil {
				first = d
				b.dialing(o, d)
			} else {
				b.differs(o, d)
			}
			if d != first && !said && b.headers(d.scope) < len(o.RequestHeaders) {
				said = true
				b.leave(first.by, spread)
			}
		}
	}
	main := b.main.scope
	for _, d := range main.near("add_header") {
		if h, ok := header(d); ok && !(b.main.Type == config.TypeRespond && strings.EqualFold(h.Name, "Content-Type")) {
			o.ResponseHeaders = append(o.ResponseHeaders, h)
		} else if !ok {
			b.leave(d, hasVars)
		}
	}
	if main.first("gzip") == "off" {
		o.Compress = false
	}
	most := int64(0)
	for _, x := range did {
		v := x.scope.first("client_max_body_size")
		if v == "0" {
			o.MaxBody = ""
			break
		}
		size := strings.NewReplacer("k", "KiB", "K", "KiB", "m", "MiB", "M", "MiB", "g", "GiB", "G", "GiB").Replace(v)
		if n, err := config.ParseSize(size); v != "" && err == nil && n > most { // 只能設一個，用最大的，才不會有地方傳不上去
			most, o.MaxBody = n, size
		}
	}
	if d := main.one("auth_basic"); d != nil && d.args[0] != "off" {
		o.Username = login
		b.leave(*d, lang.T("帳號已填入 {name}，請重新填寫密碼", login))
	}
	seen := map[*scope]bool{main: true}
	for _, x := range did[1:] {
		if seen[x.scope] {
			continue
		}
		seen[x.scope] = true
		for _, name := range []string{"add_header", "auth_basic", "gzip", "error_page"} {
			for _, d := range x.scope.own(name) {
				if h, ok := header(d); name == "add_header" && ok && (slices.Contains(o.ResponseHeaders, h) || x.Type == config.TypeRespond && strings.EqualFold(h.Name, "Content-Type")) {
					continue
				}
				b.leave(d, wholeOnly)
			}
		}
	}
}

func header(d directive) (config.HeaderRule, bool) {
	if len(d.args) < 2 {
		return config.HeaderRule{}, false
	}
	v, ok := translate(d.args[1])
	return config.HeaderRule{Op: "add", Name: d.args[0], Value: v}, ok
}

// sent 是 proxy_set_header 說的：Host 要送什麼，和其他要改的。
func (b *builder) sent(d directive) (host, value string, h *config.HeaderRule, ok bool) {
	if len(d.args) < 2 {
		return "", "", nil, false
	}
	name, raw := d.args[0], d.args[1]
	if strings.EqualFold(name, "Host") {
		switch raw {
		case "$host", "$http_host", "$host:$server_port", "$server_name":
			return config.HostKeep, "", nil, true
		case "$proxy_host":
			return config.HostTarget, "", nil, true
		}
		return config.HostCustom, raw, nil, !strings.Contains(raw, "$") && raw != ""
	}
	if automatic[strings.ToLower(name)] {
		return "", "", nil, true
	}
	if raw == "" {
		return "", "", &config.HeaderRule{Op: "remove", Name: name}, true
	}
	v, ok := translate(raw)
	return "", "", &config.HeaderRule{Op: "set", Name: name, Value: v}, ok
}

// headers 是送給伺服器時會多改幾個標頭。
func (b *builder) headers(s *scope) (n int) {
	for _, d := range append(s.near("proxy_set_header"), s.near("grpc_set_header")...) {
		if _, _, h, ok := b.sent(d); ok && h != nil {
			n++
		}
	}
	return n
}

// times 是逾時的指令，各種接法的名稱不一樣。
var times = map[string][]string{
	"dial": {"proxy_connect_timeout", "fastcgi_connect_timeout", "grpc_connect_timeout"},
	"read": {"proxy_read_timeout", "fastcgi_read_timeout", "grpc_read_timeout"},
}

func timeout(s *scope, which string) (string, *directive) {
	for _, name := range times[which] {
		if d := s.one(name); d != nil {
			return seconds(d.args[0]), d
		}
	}
	return "", nil
}

// dialing 是跟接到伺服器有關的，照第一個接到伺服器的地方。
func (b *builder) dialing(o *config.Options, x *does) {
	sets := append(x.scope.near("proxy_set_header"), x.scope.near("grpc_set_header")...)
	if len(sets) == 0 && slices.ContainsFunc(x.scope.near("include"), func(d directive) bool { return len(d.args) > 0 && base(d.args[0]) == "proxy_params" }) {
		o.HostHeader, o.RequestHeaders = config.HostKeep, []config.HeaderRule{{Op: "set", Name: "X-Real-IP", Value: "{client_ip}"}} // Debian 附的那一份
	}
	for _, d := range sets {
		host, value, h, ok := b.sent(d)
		switch {
		case !ok:
			b.leave(d, hasVars)
		case host != "":
			o.HostHeader, o.HostHeaderValue = host, value
		case h != nil:
			o.RequestHeaders = append(o.RequestHeaders, *h)
		}
	}
	for _, name := range []string{"proxy_hide_header", "fastcgi_hide_header"} {
		for _, d := range x.scope.near(name) {
			if len(d.args) > 0 {
				o.ResponseHeaders = append(o.ResponseHeaders, config.HeaderRule{Op: "remove", Name: d.args[0]})
			}
		}
	}
	if v, d := timeout(x.scope, "dial"); v != "" {
		o.DialTimeout = v
	} else if d != nil {
		b.leave(*d, noSuch)
	}
	if v, d := timeout(x.scope, "read"); v != "" {
		o.ResponseTimeout = v
	} else if d != nil {
		b.leave(*d, noSuch)
	}
	switch x.scope.first("proxy_ssl_verify") {
	case "on":
		o.VerifyTarget = config.VerifyOn
	case "off":
		o.VerifyTarget = config.VerifyOff
	}
	if x.pool.balance != "" {
		o.Balance, o.BalanceKey = x.pool.balance, x.pool.key
	}
	o.MaxFails, o.RetryAfter = cmp.Or(x.pool.maxFails, o.MaxFails), cmp.Or(x.pool.retry, o.RetryAfter)
	if d := x.scope.one("proxy_next_upstream"); d != nil {
		codes := []string{}
		for _, arg := range d.args {
			code, ok := strings.CutPrefix(arg, "http_")
			if n, err := strconv.Atoi(code); ok && err == nil && (n >= 500 || n == 429) {
				codes = append(codes, code)
			} else if ok || arg == "off" {
				b.leave(*d, noSuch)
			}
		}
		o.FailStatus = strings.Join(codes, " ")
	}
}

// differs 說出另一個接到伺服器的地方，有哪些跟第一個不一樣。
func (b *builder) differs(o *config.Options, x *does) {
	for _, name := range []string{"proxy_set_header", "grpc_set_header"} {
		for _, d := range x.scope.own(name) {
			host, value, h, ok := b.sent(d)
			if !ok || (host != "" && (host != o.HostHeader || value != o.HostHeaderValue)) || (h != nil && !slices.Contains(o.RequestHeaders, *h)) {
				b.leave(d, wholeOnly)
			}
		}
	}
	for which, now := range map[string]string{"dial": o.DialTimeout, "read": o.ResponseTimeout} {
		for _, name := range times[which] {
			for _, d := range x.scope.own(name) {
				if len(d.args) > 0 && seconds(d.args[0]) != now {
					b.leave(d, wholeOnly)
				}
			}
		}
	}
	if p := x.pool; p.balance != "" && len(x.Active()) > 1 && p.balance != o.Balance {
		if len(b.found.Site.Active()) < 2 && o.Balance == config.DefaultOptions().Balance { // 前面的只有一個目標，沒有在分
			o.Balance, o.BalanceKey = p.balance, p.key
		} else {
			b.leave(x.by, wholeOnly)
		}
	}
}

// errorPages 是 error_page。伺服器自己回的錯誤，nginx 要打開 intercept_errors 才會換掉。
func (b *builder) errorPages() {
	s := b.main.scope
	from := 600 // 接到伺服器、又沒有打開的，只有 nginx 自己的錯誤會換，DevDomain 有自己的提示頁
	until := 600
	switch {
	case b.main.Type == config.TypeFiles: // 資料夾只會有 4 開頭的
		from, until = 400, 500
	case b.main.Dials() && (s.first("proxy_intercept_errors") == "on" || s.first("fastcgi_intercept_errors") == "on"):
		from = 400
	}
	for _, d := range s.near("error_page") {
		if len(d.args) < 2 {
			continue
		}
		page := d.args[len(d.args)-1]
		codes, answer := []string{}, ""
		for _, arg := range d.args[:len(d.args)-1] {
			if code, ok := strings.CutPrefix(arg, "="); ok {
				answer = "=" + code
			} else if n, err := strconv.Atoi(arg); err == nil && n >= from && n < until {
				codes = append(codes, arg)
			}
		}
		switch {
		case !strings.HasPrefix(page, "/"):
			b.leave(d, noSuch)
		case len(codes) == 0:
			b.r.unused["error_page"], b.dropped[page] = true, true
		case answer != "" && page == "/index.html" && b.main.Type == config.TypeFiles: // 找不到就給 index.html 的另一種寫法
			b.found.Site.SPA, b.main.SPA = true, true
		case answer != "":
			b.leave(d, noSuch)
		default:
			b.found.Site.Options.ErrorPages = append(b.found.Site.Options.ErrorPages, config.ErrorPage{Status: strings.Join(codes, " "), Path: page})
		}
	}
	for _, e := range b.found.Site.Options.ErrorPages {
		delete(b.dropped, e.Path)
	}
}
