// Package nginx 讀 nginx 的設定檔，換成 DevDomain 的網域。
//
// 對應的規則照官方文件：
//   - https://nginx.org/en/docs/http/ngx_http_core_module.html （location、root、alias、try_files、error_page）
//   - https://nginx.org/en/docs/http/ngx_http_proxy_module.html （proxy_pass 帶不帶路徑）
//   - https://nginx.org/en/docs/http/ngx_http_upstream_module.html （比重、備用、怎麼分）
//   - https://nginx.org/en/docs/http/ngx_http_rewrite_module.html （return、rewrite）
package nginx

import (
	"maps"
	"net/url"
	"slices"
	"strings"

	"devdomain/internal/config"
	"devdomain/internal/moving"
	"devdomain/lang"
)

var (
	noSuch    = lang.T("不支援這個功能")
	wholeOnly = lang.T("只能套用到整個網域，無法依路徑分別設定")
	byRegexp  = lang.T("無法轉換以正規表示式指定的路徑")
	hasVars   = lang.T("包含變數，無法轉換")
	noSocket  = lang.T("無法連線到 unix socket，請改用 port")
	spread    = lang.T("這裡修改的標頭也會套用到其他路徑")
)

// Looks 是看起來像不像 nginx 的設定檔。
func Looks(text string) bool {
	list, err := parse(text)
	if err != nil {
		return false
	}
	for _, d := range list {
		if d.isBlock && slices.Contains([]string{"http", "server", "upstream", "events", "location"}, d.name) {
			return true
		}
	}
	return false
}

type reader struct {
	plan   moving.Plan
	names  *moving.Namer
	http   *scope
	unused map[string]bool
}

// Read 看出裡面有哪些網域。看不懂語法時回傳錯誤。
func Read(text string, names *moving.Namer) (moving.Plan, error) {
	list, err := parse(text)
	if err != nil {
		return moving.Plan{}, err
	}
	r := &reader{plan: moving.Plan{From: moving.FromNginx, Sites: []moving.Found{}}, names: names, http: &scope{}, unused: map[string]bool{}}
	for _, d := range list {
		if d.name == "http" && d.isBlock { // 只有 conf.d 裡面的一份時，沒有這一層
			r.http.list = append(r.http.list, d.block...)
		} else {
			r.http.list = append(r.http.list, d)
		}
	}
	servers := []*builder{}
	for _, d := range r.http.own("server") {
		servers = append(servers, r.open(d))
	}
	if len(servers) == 0 {
		var from []string
		for _, d := range r.http.own("include") {
			if len(d.args) > 0 && !files[base(d.args[0])] {
				from = append(from, d.args[0])
			}
		}
		if len(from) > 0 {
			return r.plan, lang.T("檔案中沒有網站，設定位於：{files}。請匯入這些檔案", lang.Join(from))
		}
		return r.plan, lang.T("檔案中沒有網站設定")
	}
	r.sweep(r.http, func(l moving.Left) { r.plan.Left = append(r.plan.Left, l) })
	for _, b := range r.pair(servers) {
		b.finish()
		r.plan.Sites = append(r.plan.Sites, b.found)
	}
	r.point()
	r.plan.Unused = slices.Sorted(maps.Keys(r.unused))
	return r.plan, nil
}

func base(path string) string { return path[strings.LastIndex(path, "/")+1:] }

// sweep 把沒有對應到的一條一條說出來。
func (r *reader) sweep(s *scope, leave func(moving.Left)) {
	for _, d := range s.list {
		switch {
		case d.name == "include":
			if len(d.args) > 0 && !files[base(d.args[0])] {
				leave(moving.Leave(d.line, d.text, lang.T("未讀取這個檔案，如有需要請另外匯入")))
			}
		case d.name == "stream":
			leave(moving.Leave(d.line, d.text, lang.T("這是 TCP 轉送，請在「Port 轉送」新增")))
		case d.name == "map" && len(d.args) > 0 && d.args[0] == "$http_upgrade": // WebSocket 常用的那一段，Caddy 自己會處理
		case d.name == "map", !known[d.name] && !quiet[d.name]:
			leave(moving.Leave(d.line, d.text, noSuch))
		case d.name == "proxy_redirect" && len(d.args) > 0 && !slices.Contains([]string{"default", "off"}, d.args[0]):
			leave(moving.Leave(d.line, d.text, noSuch))
		case quiet[d.name] || d.name == "proxy_redirect":
			r.unused[d.name] = true
		}
	}
}

// builder 是正在換的一個 server 區塊。
type builder struct {
	r      *reader
	d      directive
	scope  *scope
	found  moving.Found
	names  []string
	places []*place
	main   does

	plain, ssl bool // 有沒有收 http、https
	https      string
	pools      map[string]pool
	dropped    map[string]bool // 只有 nginx 自己的錯誤頁會用到的路徑
	said       map[string]bool
}

func (b *builder) leave(d directive, why *lang.Text) {
	b.found.Left = append(b.found.Left, moving.Leave(d.line, d.text, why))
}

func (r *reader) open(d directive) *builder {
	b := &builder{r: r, d: d, scope: &scope{list: d.block, outer: r.http}, pools: map[string]pool{}, dropped: map[string]bool{}, said: map[string]bool{}}
	b.found = moving.Found{Site: config.NewSite(), Names: []string{}, Line: d.line, Left: []moving.Left{}}
	for _, n := range b.scope.own("server_name") {
		for _, name := range n.args {
			name = strings.ToLower(name)
			rest, dotted := strings.CutPrefix(name, ".")
			switch {
			case strings.HasPrefix(name, "~") || strings.HasSuffix(name, ".*"):
				b.leave(n, lang.T("無法轉換名稱「{name}」", name))
			case name == "" || name == "_":
			case dotted:
				b.names = append(b.names, rest, "*."+rest)
			default:
				b.names = append(b.names, name)
			}
		}
	}
	for _, l := range b.scope.own("listen") {
		if len(l.args) == 0 || strings.HasPrefix(l.args[0], "unix:") {
			continue
		}
		if slices.Contains(l.args, "ssl") || slices.Contains(l.args, "quic") || l.args[0] == "443" || strings.HasSuffix(l.args[0], ":443") {
			b.ssl = true
		} else {
			b.plain = true
		}
	}
	b.plain = b.plain || !b.ssl
	b.collect(b.scope)
	b.main = b.home()
	b.conditions()
	return b
}

// conditions 看 server 裡的 if。常見的只有兩種：http 轉到 https，和其中一個名稱轉到另一個。
func (b *builder) conditions() {
	for _, d := range b.scope.own("if") {
		test := strings.Trim(strings.Join(d.args, " "), "() ")
		inside := &scope{list: d.block, outer: b.scope}
		var to does
		if got := inside.own("return"); len(got) == 1 && len(d.block) == 1 {
			to = b.answer(got[0], inside)
		}
		name, byHost := strings.CutPrefix(test, "$host = ")
		name = strings.Trim(name, `"'`)
		switch {
		case slices.Contains([]string{"$scheme = http", "$scheme != https", `$https = ""`, "$https =", "$https != on", "$server_port = 80", "$http_x_forwarded_proto = http"}, test) && to.upgrade:
			b.https = config.HTTPSRedirect
		case byHost && to.upgrade && b.plain: // certbot 會這樣寫，後面接 return 404
			if b.https = config.HTTPSRedirect; !b.ssl {
				b.main = to
			}
		case byHost && slices.Contains(b.names, name) && b.toAnother(inside, name):
			b.names = slices.DeleteFunc(b.names, func(n string) bool { return n == name }) // 只是把 www 轉到主要的那一個
		default:
			b.leave(d, noSuch)
		}
	}
}

// toAnother 是不是只有轉到同一個網域的另一個名稱。
func (b *builder) toAnother(s *scope, name string) bool {
	got := s.own("return")
	if len(got) != 1 || len(got[0].args) == 0 || len(s.list) != 1 {
		return false
	}
	to, tail, _ := strings.Cut(strings.Replace(got[0].args[len(got[0].args)-1], "$scheme", "https", 1), "$")
	u, err := url.Parse(to)
	return err == nil && tail == "request_uri" && u.Host != name && slices.Contains(b.names, u.Host)
}

// pair 把 http 和 https 分開寫的合成一個。只是把 http 轉到 https 的不用另外新增。
func (r *reader) pair(all []*builder) (out []*builder) {
	upgraded := map[string]bool{}
	for _, b := range all {
		if b.main.upgrade {
			for _, n := range b.names {
				upgraded[n] = true
			}
		}
	}
	all = slices.DeleteFunc(all, func(b *builder) bool {
		host, ok := moving.OnlyWWW(b.names, config.Site{Action: b.main.Action})
		i := slices.IndexFunc(all, func(x *builder) bool { return x != nil && x != b && !x.main.upgrade && slices.Contains(x.names, host) })
		if !ok || i < 0 || b.main.upgrade {
			return false
		}
		all[i].names = append(all[i].names, b.names...)
		return true
	})
	for _, b := range all {
		if closed := b.scope.own("return"); len(closed) > 0 && len(closed[0].args) > 0 && closed[0].args[0] == "444" { // 擋掉不認得的名稱
			r.plan.Left = append(r.plan.Left, moving.Leave(b.d.line, b.d.text+" { return 444; }", noSuch))
			continue
		}
		if b.main.upgrade {
			if !slices.ContainsFunc(all, func(x *builder) bool {
				return !x.main.upgrade && slices.ContainsFunc(x.names, func(n string) bool { return slices.Contains(b.names, n) })
			}) {
				r.plan.Left = append(r.plan.Left, moving.Leave(b.d.line, strings.TrimSpace("server "+strings.Join(b.names, " ")), lang.T("http 轉址到 https 為預設行為，不需設定")))
			}
			continue
		}
		switch {
		case b.https != "":
		case slices.ContainsFunc(b.names, func(n string) bool { return upgraded[n] }), !b.plain:
			b.https = config.HTTPSRedirect
		default:
			b.https = config.HTTPSBoth
		}
		out = append(out, b)
	}
	return out
}

// point 把轉址的目的地也換成新的名稱，不然會轉到真的網站。
func (r *reader) point() {
	for i := range r.plan.Sites {
		for _, a := range r.plan.Sites[i].Site.Actions() {
			u, err := url.Parse(a.RedirectTo)
			if err != nil || a.Type != config.TypeRedirect {
				continue
			}
			if to, ok := r.names.Now[strings.ToLower(u.Hostname())]; ok {
				u.Scheme, u.Host = "https", to
				a.RedirectTo = u.String()
			}
		}
	}
}
