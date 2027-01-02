package nginx

import (
	"net/url"
	"slices"
	"strconv"
	"strings"

	"devdomain/internal/config"
	"devdomain/internal/moving"
	"devdomain/lang"
)

// place 是一個 location。
type place struct {
	d     directive
	scope *scope
	kind  string // =、^~、~、~*、@，或空白
	path  string // 寫的樣子
	at    string // 換成一般的路徑之後，空白是換不過來
	exact bool
	done  bool // 已經用在別的地方，例如 PHP
	busy  bool // 正在看這一個
}

func (p *place) byRegexp() bool { return strings.HasPrefix(p.kind, "~") }

// does 是一個地方要做什麼。
type does struct {
	config.Action
	change
	ok      bool
	scope   *scope
	by      directive // 決定要做什麼的那一條
	upgrade bool      // 只是把 http 轉到 https
	pool    pool
}

// collect 找出全部的 location，寫在 location 裡面的也算。
func (b *builder) collect(s *scope) {
	for _, d := range s.own("location") {
		p := &place{d: d, scope: &scope{list: d.block, outer: s}}
		switch {
		case len(d.args) > 1:
			p.kind, p.path = d.args[0], d.args[1]
		case len(d.args) == 0:
			continue
		default:
			p.path = d.args[0]
			for _, k := range []string{"~*", "^~", "~", "=", "@"} { // 中間可以不空格
				if rest, ok := strings.CutPrefix(p.path, k); ok {
					p.kind, p.path = k, rest
					break
				}
			}
		}
		switch {
		case p.kind == "@":
		case p.byRegexp():
			p.at, p.exact, _ = plainRegexp(p.path)
		default:
			p.at, p.exact = p.path, p.kind == "="
		}
		b.places = append(b.places, p)
		b.collect(p.scope)
	}
}

// home 是整個網域要做什麼。
func (b *builder) home() does {
	for _, d := range b.scope.own("return") {
		if got := b.answer(d, b.scope); got.ok {
			return got
		}
	}
	for _, p := range b.places {
		if p.kind != "@" && !p.exact && (p.at == "/" || (p.byRegexp() && whole(p.path))) {
			p.done = true
			p.at = "/"
			if got := b.resolve(p); got.ok {
				return got
			}
			break
		}
	}
	if got := b.resolve(&place{d: b.d, scope: b.scope, at: "/"}); got.ok {
		return got
	}
	a := config.NewAction()
	a.Type, a.Status = config.TypeRespond, 404 // nginx 也找不到
	return does{Action: a, ok: true, scope: b.scope}
}

// resolve 看一個 location 要做什麼。
func (b *builder) resolve(p *place) does {
	s := p.scope
	for _, d := range s.own("return") {
		return b.answer(d, s)
	}
	moved := change{}
	for _, d := range s.own("rewrite") {
		if len(d.args) < 2 {
			continue
		}
		flag := ""
		if len(d.args) > 2 {
			flag = d.args[2]
		}
		to := d.args[1]
		if flag == "redirect" || flag == "permanent" || strings.HasPrefix(to, "http") || strings.HasPrefix(to, "$scheme") {
			code := map[bool]int{true: 301, false: 302}[flag == "permanent"]
			if got := b.redirect(d, strings.ReplaceAll(strings.TrimSuffix(to, "?"), "/$1", "$request_uri"), code, s); whole(d.args[0]) && got.ok {
				return got
			}
			b.leave(d, byRegexp)
			continue
		}
		if c, ok := plainRewrite(d.args[0], to); ok && moved == (change{}) {
			moved = c
			continue
		}
		b.leave(d, byRegexp)
	}
	for _, name := range []string{"proxy_pass", "grpc_pass"} {
		for _, d := range s.own(name) {
			return b.proxy(d, p, moved)
		}
	}
	if !p.byRegexp() {
		for _, d := range s.own("fastcgi_pass") {
			return b.php(d, s, p)
		}
	}
	for _, name := range []string{"uwsgi_pass", "scgi_pass", "memcached_pass"} {
		for _, d := range s.own(name) {
			b.leave(d, noSuch)
			return does{}
		}
	}
	return b.files(p)
}

// answer 是 return。
func (b *builder) answer(d directive, s *scope) does {
	if len(d.args) == 0 {
		return does{}
	}
	code, err := strconv.Atoi(d.args[0])
	if err != nil {
		return b.redirect(d, d.args[0], 302, s)
	}
	if len(d.args) > 1 && slices.Contains([]int{301, 302, 303, 307, 308}, code) {
		return b.redirect(d, d.args[1], code, s)
	}
	if code < 200 || code > 599 || code == 444 {
		return does{}
	}
	a := config.NewAction()
	a.Type, a.Status = config.TypeRespond, code
	if len(d.args) > 1 {
		a.Body, a.ContentType = d.args[1], "text/plain"
		if t := s.first("default_type"); t != "" {
			a.ContentType = t
		}
		for _, h := range s.near("add_header") {
			if len(h.args) > 1 && strings.EqualFold(h.args[0], "Content-Type") {
				a.ContentType = h.args[1]
			}
		}
		if strings.Contains(a.Body, "$") {
			b.leave(d, hasVars)
		}
	}
	return does{Action: a, ok: true, scope: s, by: d}
}

// redirect 是轉到別的網址。
func (b *builder) redirect(d directive, to string, code int, s *scope) does {
	a := config.NewAction()
	a.Type, a.RedirectCode, a.KeepPath = config.TypeRedirect, code, false
	if code == 303 {
		a.RedirectCode = 302
	}
	secure := strings.HasPrefix(to, "https://")
	if rest, ok := strings.CutPrefix(to, "$scheme://"); ok {
		to = "https://" + rest
	}
	for _, tail := range []string{"$request_uri", "$uri$is_args$args", "$uri?$args", "$uri"} {
		if rest, ok := strings.CutSuffix(to, tail); ok {
			to, a.KeepPath = rest, true
			break
		}
	}
	same := false
	for _, host := range []string{"$host", "$server_name", "$http_host"} {
		if rest, ok := strings.CutPrefix(to, "https://"+host); ok {
			to, same = rest, true
		}
	}
	u, err := url.Parse(to)
	if err != nil || strings.Contains(to, "$") {
		b.leave(d, hasVars)
		return does{}
	}
	same = same || slices.Contains(b.names, u.Hostname())
	if same && (to == "" || u.Path == "" || u.Path == "/") && a.KeepPath {
		if secure && b.plain {
			return does{Action: a, ok: true, upgrade: true, scope: s, by: d}
		}
		return does{} // 轉到自己，不會停
	}
	if to == "" {
		to = "/"
	}
	a.RedirectTo = to
	return does{Action: a, ok: true, scope: s, by: d}
}

// proxy 是 proxy_pass 和 grpc_pass。
func (b *builder) proxy(d directive, p *place, moved change) does {
	if len(d.args) == 0 {
		return does{}
	}
	scheme, rest, ok := strings.Cut(b.expand(p.scope, d.args[0]), "://")
	if !ok {
		if scheme, rest = "http", d.args[0]; d.name == "grpc_pass" { // 沒有寫開頭時，nginx 當成 grpc://
			scheme = "grpc"
		}
	}
	if strings.HasPrefix(rest, "unix:") {
		b.leave(d, noSocket)
		return does{}
	}
	host, path, hasPath := strings.Cut(rest, "/")
	if strings.Contains(host, "$") {
		b.leave(d, hasVars)
		return does{}
	}
	a := config.NewAction()
	a.Scheme = map[string]string{"https": "https", "grpc": "h2c", "grpcs": "https"}[scheme]
	if a.Scheme == "" {
		a.Scheme = "http"
	}
	pool := b.pool(host, map[bool]string{true: "443", false: "80"}[a.Scheme == "https"], d)
	if len(pool.targets) == 0 {
		return does{}
	}
	a.Targets, a.Shares = pool.targets, pool.shares
	out := does{Action: a, ok: true, scope: p.scope, by: d, pool: pool}
	switch {
	case moved != (change{}): // rewrite 之後，proxy_pass 的路徑就不算了
		out.change = moved
	case hasPath && p.byRegexp():
		if c, ok := plainRewrite(p.path, "/"+path); ok {
			out.change = c
		} else {
			b.leave(d, byRegexp)
			return does{}
		}
	case hasPath && strings.Contains(path, "$"):
		if path != "$request_uri" {
			b.leave(d, hasVars)
		}
	case hasPath:
		out.change = change{p.at, "/" + path}
	}
	return out
}

// expand 換掉用 set 給固定內容的變數。
func (b *builder) expand(s *scope, text string) string {
	for x := s; x != nil; x = x.outer {
		for _, d := range x.own("set") {
			if len(d.args) == 2 && !strings.Contains(d.args[1], "$") {
				name := strings.TrimPrefix(d.args[0], "$")
				text = strings.ReplaceAll(text, "${"+name+"}", d.args[1])
				text = variableRE.ReplaceAllStringFunc(text, func(v string) string {
					if v == "$"+name {
						return d.args[1]
					}
					return v
				})
			}
		}
	}
	return text
}

// pool 是 proxy_pass 接到的地方：一個位址，或一組 upstream。
type pool struct {
	targets  []string
	shares   map[string]config.Share
	balance  string
	key      string
	maxFails int
	retry    string
}

func (b *builder) pool(host, port string, by directive) pool {
	if got, ok := b.pools[host]; ok {
		return got
	}
	out := pool{shares: map[string]config.Share{}}
	target := func(address string, d directive) string {
		if strings.HasPrefix(address, "unix:") {
			b.leave(d, noSocket)
			return ""
		}
		if t, err := config.ParseTarget(address + ":" + port); err == nil && !strings.HasSuffix(address, "]") && strings.Count(address, ":") == 0 {
			address = t.String()
		}
		t, err := config.ParseTarget(address)
		if err != nil {
			b.leave(d, lang.Wrap(err))
			return ""
		}
		if name, ok := moving.ContainerName(t.String()); ok && !b.said[name] {
			b.said[name] = true
			b.leave(d, lang.T("{name}可能是 container 的名稱，必須在同一個網路才能連線。無法連線時請改為 localhost", name))
		}
		return t.String()
	}
	group := slices.IndexFunc(b.r.http.own("upstream"), func(d directive) bool { return len(d.args) > 0 && d.args[0] == host })
	if group < 0 {
		if t := target(host, by); t != "" {
			out.targets = []string{t}
		}
		b.pools[host] = out
		return out
	}
	s := &scope{list: b.r.http.own("upstream")[group].block}
	backups := []string{}
	backup := map[string]directive{}
	for _, d := range s.own("server") {
		if len(d.args) == 0 {
			continue
		}
		t := target(d.args[0], d)
		if t == "" || slices.Contains(out.targets, t) || slices.Contains(backups, t) {
			continue
		}
		share := config.Share{Weight: 1}
		spare := false
		for _, arg := range d.args[1:] {
			name, value, _ := strings.Cut(arg, "=")
			n, _ := strconv.Atoi(value)
			switch name {
			case "weight":
				share.Weight = max(1, min(n, 100))
				if n > 100 {
					b.leave(d, lang.T("{target}的比重必須介於 1 到 {most}", t, 100))
				}
			case "down":
				share.Off = true
			case "backup":
				spare = true
			case "max_fails":
				if n > 0 {
					out.maxFails = max(out.maxFails, min(n, 100))
				} else {
					b.leave(d, noSuch)
				}
			case "fail_timeout":
				out.retry = seconds(value)
			case "resolve", "max_conns", "slow_start", "route", "service":
				b.leave(d, noSuch)
			}
		}
		if share != (config.Share{Weight: 1}) {
			out.shares[t] = share
		}
		if spare {
			backups, backup[t] = append(backups, t), d
		} else {
			out.targets = append(out.targets, t)
		}
	}
	main := slices.DeleteFunc(slices.Clone(out.targets), func(t string) bool { return out.shares[t].Off })
	if len(main) > 1 {
		out.balance = "round_robin"
	}
	for _, t := range backups {
		if len(main) > 1 { // 「照順序」只能接在一個後面
			out.shares[t] = config.Share{Weight: 1, Off: true}
			b.leave(backup[t], lang.T("備用目標已設為「停用」，其他目標異常時需手動啟用"))
		}
		out.targets = append(out.targets, t)
	}
	b.balance(s, &out)
	b.r.sweep(&scope{list: slices.DeleteFunc(slices.Clone(s.list), func(d directive) bool { return policies[d.name] })}, func(l moving.Left) { b.found.Left = append(b.found.Left, l) })
	b.pools[host] = out
	return out
}

var policies = words("least_conn ip_hash hash random sticky")

// balance 是怎麼分。
func (b *builder) balance(s *scope, out *pool) {
	for _, d := range s.list {
		if !policies[d.name] {
			continue
		}
		if d.name == "hash" && len(d.args) > 0 {
			name, key := "", ""
			for prefix, balance := range map[string]string{"$http_": "header", "$arg_": "query"} {
				if rest, ok := strings.CutPrefix(d.args[0], prefix); ok && rest != "" {
					name, key = balance, rest
				}
			}
			switch {
			case name == "header":
				out.balance, out.key = name, headerName(key)
			case name == "query":
				out.balance, out.key = name, key
			case d.args[0] == "$remote_addr" || d.args[0] == "$binary_remote_addr":
				out.balance = "ip_hash"
			default:
				b.leave(d, noSuch)
			}
			continue
		}
		if d.name == "sticky" || d.name == "hash" {
			b.leave(d, noSuch)
			continue
		}
		out.balance = d.name
	}
}

// php 是把 .php 交給 PHP-FPM。
func (b *builder) php(d directive, s *scope, p *place) does {
	if len(d.args) == 0 {
		return does{}
	}
	a := config.NewAction()
	a.Type, a.Browse = config.TypePHP, true
	a.Folder = p.scope.first("root")
	address, from := b.expand(s, d.args[0]), pool{}
	if strings.HasPrefix(address, "unix:") {
		a.Targets = []string{"localhost:9000"}
		b.leave(d, lang.T("無法連線到 unix socket，已填入 localhost:9000。請將 PHP-FPM 改為使用 port"))
	} else {
		from = b.pool(address, "9000", d)
		if a.Targets, a.Shares = from.targets, from.shares; len(a.Targets) == 0 {
			return does{}
		}
	}
	if strings.HasPrefix(a.Folder, "/") {
		a.PHPRoot = a.Folder
	}
	for _, f := range s.near("fastcgi_param") {
		if len(f.args) > 1 && f.args[0] == "SCRIPT_FILENAME" {
			if root, _, ok := strings.Cut(f.args[1], "$"); ok && root != "" {
				a.PHPRoot = strings.TrimSuffix(root, "/")
			}
		}
	}
	b.folder(a, p)
	return does{Action: a, ok: true, scope: s, by: d, pool: from}
}

// phpInside 是這一層裡面有沒有 location ~ \.php$。
func (b *builder) phpInside(s *scope) *place {
	for _, p := range b.places {
		if p.scope.outer == s && p.byRegexp() && strings.Contains(p.path, "php") && len(p.scope.own("fastcgi_pass")) > 0 {
			return p
		}
	}
	return nil
}

func (b *builder) folder(a config.Action, p *place) {
	if d := p.scope.one("root"); d != nil && a.Folder != "" && !strings.HasPrefix(a.Folder, "/") && !strings.Contains(a.Folder, ":") && !b.said["root"] {
		b.said["root"] = true
		b.leave(*d, lang.T("無法判斷資料夾，請重新選擇"))
	}
}

// files 是直接給檔案：root、alias 和 try_files。
func (b *builder) files(p *place) does {
	s := p.scope
	tries := s.own("try_files")
	if len(tries) == 0 && p.at == "/" {
		tries = b.scope.own("try_files")
	}
	last := ""
	if len(tries) > 0 && len(tries[0].args) > 0 {
		last = tries[0].args[len(tries[0].args)-1]
	}
	if name, ok := strings.CutPrefix(last, "@"); ok {
		for _, x := range b.places {
			if x.kind == "@" && x.path == name && !x.busy {
				x.done, x.busy = true, true // 可能又指回自己
				at := *p
				at.scope = x.scope
				got := b.resolve(&at)
				x.busy = false
				if got.ok && got.Dials() && len(got.Targets) > 0 && s.first("root") != "" {
					b.leave(tries[0], lang.T("不支援找不到檔案時才送往伺服器，全部請求都會送往{target}", lang.Join(got.Targets)))
				}
				return got
			}
		}
	}
	a := config.NewAction()
	a.Type = config.TypeFiles
	a.Browse = s.first("autoindex") == "on"
	out := does{ok: true, scope: s, by: p.d}
	if got := s.own("alias"); len(got) > 0 && len(got[0].args) > 0 {
		if p.exact || p.byRegexp() { // 指到一個檔案，不是資料夾
			b.leave(got[0], noSuch)
			return does{}
		}
		a.Folder, out.change = got[0].args[0], change{strings.TrimSuffix(p.at, "/") + "/", "/"}
	} else if a.Folder = s.first("root"); a.Folder == "" {
		return does{}
	}
	if strings.Contains(a.Folder, "$") {
		b.leave(*s.one("root"), hasVars)
		a.Folder = ""
	}
	inside := b.phpInside(s)
	if inside == nil && p.at == "/" {
		inside = b.phpInside(b.scope)
	}
	if inside != nil && out.change == (change{}) {
		inside.done = true
		return b.php(inside.scope.own("fastcgi_pass")[0], inside.scope, p)
	}
	page, _, _ := strings.Cut(strings.TrimSuffix(last, "$is_args$args"), "?")
	switch {
	case page == "/index.html" || page == "index.html":
		a.SPA = true
	case last != "" && !strings.HasPrefix(last, "=") && !strings.HasPrefix(last, "$uri"):
		b.leave(tries[0], noSuch)
	}
	for _, d := range s.near("index") {
		if !slices.ContainsFunc(d.args, func(f string) bool { return strings.HasPrefix(f, "index.") }) {
			b.leave(d, noSuch)
		}
	}
	b.folder(a, p)
	out.Action = a
	return out
}

// seconds 把 nginx 的時間換成我們的。沒有寫單位的是秒。
func seconds(text string) string {
	if _, err := strconv.Atoi(text); err == nil {
		return text + "s"
	}
	if _, err := config.ParseDuration(text); err != nil {
		return ""
	}
	return text
}
