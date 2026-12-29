// Package importing 讀使用者自己寫的 Caddyfile，換成 DevDomain 的網域。
//
// 每條指令是什麼意思問真的 Caddy（caddy adapt），這裡只照換行和大括號切開。換得過來的放進對應的設定，
// 其他的照原樣放進「自訂指令」。接到伺服器的指令不能照原樣放：裡面的 localhost 會變成 container 自己。
package importing

import (
	"context"
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strings"

	"devdomain/internal/config"
	"devdomain/internal/moving"
	"devdomain/lang"
)

var (
	noSuch    = lang.T("這裡沒有這個功能")
	wholeOnly = lang.T("只能整個網域一起設，不能每個路徑分開")
	byMatcher = lang.T("這種條件換不過來")
	spread    = lang.T("這裡改的標頭，其他路徑也會一起改")
)

// Read 看出裡面有哪些網域。
func Read(ctx context.Context, adapt Adapt, text string, names *moving.Namer) (moving.Plan, error) {
	plan := moving.Plan{From: moving.FromCaddy, Sites: []moving.Found{}}
	text, plan.Left = fillEnv(text)
	top, err := tree(lines(text))
	if err != nil {
		return plan, err
	}
	unused := map[string]bool{}
	snippets, sites := map[string][]statement{}, []statement{}
	for i := 0; i < len(top); i++ {
		s := top[i]
		switch {
		case s.text == "" && s.block: // 整體選項
			for _, x := range s.body {
				unused[x.name()] = true
			}
		case s.block && strings.HasPrefix(s.text, "("):
			snippets[strings.Trim(s.text, "()")] = s.body
		case s.block && strings.HasPrefix(s.text, "&("):
			plan.Left = append(plan.Left, moving.Leave(s.line, moving.Short(s.text), noSuch))
		case s.name() == "import":
			plan.Left = append(plan.Left, unread(s))
		default:
			for !s.block && strings.HasSuffix(s.text, ",") && i+1 < len(top) { // 網域可以分成好幾行寫
				i++
				s.text, s.block, s.body = s.text+" "+top[i].text, top[i].block, top[i].body
			}
			if !s.block { // 只有一個網域時可以不寫大括號，後面的全部都是它的
				s.block, s.body = true, top[i+1:]
				i = len(top)
			}
			sites = append(sites, s)
		}
	}
	builders, questions := []*builder{}, []*asked{}
	e := &expander{snippets: snippets, missing: func(x statement) { plan.Left = append(plan.Left, unread(x)) }}
	for _, s := range sites {
		s.body = e.expand(s.body, 0)
		b := newBuilder(s, unused)
		b.body = b.drop(b.body)
		b.ask(b.body, "")
		builders = append(builders, b)
		for _, q := range b.questions {
			questions = append(questions, q)
		}
	}
	if e.count > moving.MaxStatements {
		return plan, moving.ErrTooBig
	}
	if err := ask(ctx, adapt, questions); err != nil {
		return plan, err
	}
	if !slices.ContainsFunc(questions, func(q *asked) bool { return q.err == nil }) { // 隨便一個文字檔，都能當成一個網域加上好幾條指令
		return plan, lang.T("看不懂這個檔案。可以匯入的是 DevDomain 匯出的設定檔、nginx 的設定檔和 Caddyfile")
	}
	for _, b := range builders {
		b.build()
	}
	for _, b := range builders {
		host, ok := moving.OnlyWWW(b.names, b.found.Site)
		i := slices.IndexFunc(builders, func(x *builder) bool { return x != b && !x.upgrade && !x.merged && slices.Contains(x.names, host) })
		if ok && i >= 0 && !b.upgrade {
			b.merged = true
			builders[i].names = append(builders[i].names, b.names...)
		}
	}
	for _, b := range builders {
		if b.merged {
			continue
		}
		if b.upgrade { // 只是把 http 轉到 https
			if !slices.ContainsFunc(builders, func(x *builder) bool {
				return !x.upgrade && slices.ContainsFunc(x.names, func(n string) bool { return slices.Contains(b.names, n) })
			}) {
				plan.Left = append(plan.Left, moving.Leave(b.found.Line, moving.Short(b.head), lang.T("只是把 http 轉到 https，本來就會這樣")))
			}
			continue
		}
		b.found.Names, b.found.Site.Domains = append([]string{}, b.names...), names.Names(b.names)
		plan.Sites = append(plan.Sites, b.found)
	}
	for i := range plan.Sites { // 轉址的目的地也換成新的名稱，不然會轉到真的網站
		for _, a := range plan.Sites[i].Site.Actions() {
			u, err := url.Parse(a.RedirectTo)
			if err != nil || a.Type != config.TypeRedirect {
				continue
			}
			if to, ok := names.Now[strings.ToLower(u.Hostname())]; ok {
				u.Scheme, u.Host = "https", to
				a.RedirectTo = u.String()
			}
		}
	}
	plan.Unused = slices.Sorted(maps.Keys(unused))
	return plan, nil
}

func unread(s statement) moving.Left {
	return moving.Leave(s.line, moving.Short(s.text), lang.T("沒有讀這個檔案，要的話另外匯入"))
}

// quiet 是 DevDomain 自己管的，不用另外說。
var quiet = []string{"tls", "log", "log_skip", "log_append", "log_name", "bind", "encode", "skip_log"}

// responders 是會回答請求的指令，照 Caddy 執行的先後。
var responders = []string{"redir", "respond", "reverse_proxy", "php_fastcgi", "file_server"}

type builder struct {
	head      string
	body      []statement
	found     moving.Found
	names     []string
	matchers  []statement
	questions map[int]*asked // 第幾行 → 問 Caddy 的
	unused    map[string]bool
	raw       []statement
	dialed    []answer // 接到伺服器的
	said      map[string]bool
	ruled     map[string]int // 規則是第幾行寫的
	upgrade   bool
	merged    bool // 併進同一個網域了
}

func newBuilder(s statement, unused map[string]bool) *builder {
	b := &builder{head: s.text, body: s.body, questions: map[int]*asked{}, unused: unused, said: map[string]bool{}, ruled: map[string]int{}}
	b.found = moving.Found{Site: config.NewSite(), Names: []string{}, Line: s.line, Left: []moving.Left{}}
	plain := 0
	all := strings.FieldsFunc(s.text, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
	for _, address := range all {
		scheme, host, ok := strings.Cut(address, "://")
		if !ok {
			scheme, host = "", address
		}
		host, _, _ = strings.Cut(host, "/")
		if i := strings.LastIndex(host, ":"); i >= 0 && !strings.HasSuffix(host, "]") {
			if host[i:] == ":80" {
				scheme = "http"
			}
			host = host[:i]
		}
		if scheme == "http" {
			plain++
		}
		if host = strings.ToLower(host); host != "" && !slices.Contains(b.names, host) {
			b.names = append(b.names, host)
		}
	}
	if plain > 0 { // 有收 http，就兩種都開
		b.found.Site.Options.HTTPS = config.HTTPSBoth
	}
	for _, x := range s.body {
		if strings.HasPrefix(x.text, "@") && !moving.ReadsInside(x.String()) {
			b.matchers = append(b.matchers, x)
		}
	}
	return b
}

func (b *builder) leave(s statement, why *lang.Text) {
	b.found.Left = append(b.found.Left, moving.Leave(s.line, moving.Short(s.text), why))
}

// drop 拿掉會讀到 container 裡面的指令。
func (b *builder) drop(body []statement) (out []statement) {
	for _, s := range body {
		if moving.ReadsInside(s.text) {
			b.leave(s, lang.T("裡面有變數，換不過來"))
			continue
		}
		s.body = b.drop(s.body)
		out = append(out, s)
	}
	return out
}

// ask 準備要問 Caddy 的。handle 這種裡面還有指令的，只問條件，裡面的另外問。
func (b *builder) ask(body []statement, matchers string) {
	for _, s := range body {
		if strings.HasPrefix(s.text, "@") {
			matchers += s.String() + "\n"
		}
	}
	for _, s := range body {
		name := s.name()
		switch {
		case strings.HasPrefix(name, "@"), slices.Contains(quiet, name), name == "handle_errors":
			continue
		case s.block && isGroup(name):
			b.questions[key(s)] = &asked{text: matchers + s.text + " {\nrespond ok\n}"}
			b.ask(s.body, matchers)
		default:
			b.questions[key(s)] = &asked{text: matchers + s.String()}
		}
	}
}

func isGroup(name string) bool { return name == "handle" || name == "handle_path" || name == "route" }

// key 分辨每一條。同一個片段用兩次時行數一樣，內容不一樣才要分開。
func key(s statement) int {
	n := s.line
	for _, r := range s.String() {
		n = n*31 + int(r)
	}
	return n
}

// level 是正在看的一層：整個網域，或某個路徑底下。
type level struct {
	at    *place
	when  []config.Condition
	strip bool

	root    string
	spa     bool
	rewrite string
	all     []answer
}

// answer 是一條會回答請求的指令。
type answer struct {
	s       statement
	action  config.Action
	options func(*config.Options) // 接到伺服器時一起設的
	places  []place
	when    []config.Condition
}

func (b *builder) build() {
	top := &level{}
	b.level(b.body, top)
	b.finish(top)
	b.share()
	if !b.answered(top) {
		b.found.Site.Type, b.found.Site.Status = config.TypeRespond, 404 // Caddy 會回空白的 200，這裡說清楚
	}
	custom := []string{}
	for _, m := range b.matchers { // 照原樣放進去的指令有用到的條件
		if slices.ContainsFunc(b.raw, func(s statement) bool { return slices.Contains(strings.Fields(s.String()), m.name()) }) {
			custom = append(custom, m.String())
		}
	}
	for _, s := range b.raw {
		custom = append(custom, s.String())
	}
	b.found.Site.Options.Custom = strings.Join(custom, "\n")
}

func (b *builder) answered(l *level) bool {
	return slices.ContainsFunc(l.all, func(a answer) bool { return len(a.places) == 0 && len(a.when) == 0 })
}

// level 看一層裡面的每一條。
func (b *builder) level(body []statement, l *level) {
	body = slices.Clone(body)
	slices.SortStableFunc(body, func(x, y statement) int { // 底下的 handle 要用到，寫在後面也一樣
		return first(x.name() == "root") - first(y.name() == "root")
	})
	for _, s := range body {
		name := s.name()
		if strings.HasPrefix(name, "@") {
			continue
		}
		if slices.Contains(quiet, name) {
			b.unused[name] = true
			continue
		}
		if name == "handle_errors" {
			b.keep(s, l)
			continue
		}
		q := b.questions[key(s)]
		if q == nil || q.err != nil || len(q.routes) == 0 || len(q.routes[0].Handle) == 0 {
			why := noSuch
			if q != nil && q.err != nil {
				why = lang.Wrap(q.err)
			}
			b.leave(s, why)
			continue
		}
		places, when, whole, ok := matched(q.routes[0].Match)
		if s.block && isGroup(name) {
			b.group(s, l, places, when, whole, ok)
			continue
		}
		if name == "php_fastcgi" { // 會展開成好幾條，條件不一定在第一條
			places, when, whole, ok = nil, []config.Condition{}, true, true
			if args := s.args(); len(args) > 0 && (strings.HasPrefix(args[0], "/") || strings.HasPrefix(args[0], "@")) {
				ok = false
			}
		}
		if slices.Contains(responders, name) {
			if !ok {
				if name == "redir" || name == "respond" {
					b.keep(s, l)
				} else {
					b.leave(s, byMatcher)
				}
				continue
			}
			if got, ok := b.answer(s, q.routes, l); ok {
				got.places, got.when = places, when
				l.all = append(l.all, got)
			}
			continue
		}
		b.property(s, l, q.routes[0].Handle[0], whole)
	}
}

func first(yes bool) int {
	if yes {
		return 0
	}
	return 1
}

// keep 照原樣放進自訂指令。只有整個網域的才行，路徑底下的放不進去。
func (b *builder) keep(s statement, l *level) {
	if l.at != nil {
		b.leave(s, wholeOnly)
		return
	}
	b.raw = append(b.raw, s)
}

// group 是 handle、handle_path 和 route。
func (b *builder) group(s statement, l *level, places []place, when []config.Condition, whole, ok bool) {
	if whole { // 沒有條件，就是其他的都用這個
		b.level(s.body, l)
		return
	}
	if !ok || len(places) == 0 && len(when) == 0 {
		b.leave(s, byMatcher)
		return
	}
	if len(places) == 0 {
		places = []place{{path: "/"}}
	}
	for _, p := range places {
		if l.at != nil && (l.strip || len(l.when) > 0 || !strings.HasPrefix(p.path, strings.TrimSuffix(l.at.path, "/")+"/")) {
			b.leave(s, byMatcher)
			return
		}
		inside := &level{at: &p, when: when, strip: s.name() == "handle_path" && !p.exact, root: l.root}
		b.level(s.body, inside)
		b.finish(inside)
	}
}

// property 是不會回答請求，只是改東西的。
func (b *builder) property(s statement, l *level, h handler, whole bool) {
	o := &b.found.Site.Options
	top := l.at == nil
	switch {
	case !whole && !top && s.name() != "try_files":
		b.leave(s, wholeOnly)
	case s.name() == "root" && h.Handler == "vars" && whole:
		l.root = h.Root
	case s.name() == "try_files": // 自己就帶著「有沒有這個檔案」的條件
		last := ""
		if args := s.args(); len(args) > 0 {
			last = args[len(args)-1]
		}
		if last == "/index.html" || last == "index.html" {
			l.spa = true
		} else if !strings.HasPrefix(last, "/index.php") && !strings.HasPrefix(last, "{path}") {
			b.leave(s, noSuch)
		}
	case h.Handler == "rewrite" && !top && h.Strip != "" && h.Strip == strings.TrimSuffix(l.at.path, "/") && !l.at.exact:
		l.strip = true
	case h.Handler == "rewrite" && !top && l.strip && strings.HasSuffix(h.URI, "{http.request.uri}") && !strings.Contains(strings.TrimSuffix(h.URI, "{http.request.uri}"), "{"):
		l.rewrite = strings.TrimSuffix(h.URI, "{http.request.uri}")
	case h.Handler == "rewrite" && !top && l.at.exact && strings.HasPrefix(h.URI, "/") && !strings.ContainsAny(h.URI, "{?"):
		l.rewrite = h.URI
	case !top:
		b.leave(s, wholeOnly)
	case h.Handler == "headers" && whole:
		requests, ok1 := h.Request.rules()
		responses, ok2 := h.Response.rules()
		if !ok1 || !ok2 {
			b.raw = append(b.raw, s)
			return
		}
		o.RequestHeaders, o.ResponseHeaders = append(o.RequestHeaders, requests...), append(o.ResponseHeaders, responses...)
	case h.Handler == "request_body" && whole && h.MaxSize > 0:
		o.MaxBody = size(h.MaxSize)
	case h.Handler == "authentication" && whole:
		name, hash, ok := h.account()
		if !ok || o.Username != "" {
			b.raw = append(b.raw, s)
			return
		}
		o.Username, o.PasswordHash = name, hash
	default:
		b.raw = append(b.raw, s)
	}
}

// answer 看懂會回答請求的指令。
func (b *builder) answer(s statement, routes []route, l *level) (answer, bool) {
	a, h := config.NewAction(), routes[0].Handle[0]
	out := answer{s: s}
	switch s.name() {
	case "redir":
		to := h.location()
		a.Type, a.RedirectCode, a.KeepPath = config.TypeRedirect, h.status(302), false
		if rest, ok := strings.CutSuffix(to, "{http.request.uri}"); ok {
			to, a.KeepPath = rest, true
		}
		if to == "https://{http.request.host}" && a.KeepPath && l.at == nil {
			b.upgrade = true
			return out, false
		}
		if to == "" || strings.Contains(to, "{") || !slices.Contains([]int{301, 302, 307, 308}, a.RedirectCode) {
			b.keep(s, l)
			return out, false
		}
		a.RedirectTo = to
	case "respond":
		a.Type, a.Body, a.Status = config.TypeRespond, h.Body, h.status(200)
		if strings.Contains(a.Body, "{http.") || a.Status < 200 {
			b.keep(s, l)
			return out, false
		}
	case "file_server":
		a.Type, a.Browse = config.TypeFiles, h.Browse != nil
		a.Folder = h.Root
		for _, x := range s.body {
			if !slices.Contains([]string{"root", "browse", "precompressed"}, x.name()) {
				b.leave(x, noSuch)
			}
		}
	case "php_fastcgi", "reverse_proxy":
		for _, r := range flat(routes) {
			for _, h := range r.Handle {
				if h.Handler == "reverse_proxy" {
					return b.proxy(s, h)
				}
			}
		}
		b.leave(s, noSuch)
		return out, false
	}
	out.action = a
	return out, true
}

// proxied 是接到伺服器時看得懂的選項，其他的說出來。
var proxied = strings.Fields(`to lb_policy lb_try_duration lb_retries lb_try_interval fail_duration max_fails unhealthy_status
	health_uri health_interval health_timeout health_status header_up header_down flush_interval transport stream_close_delay root split index env resolve_root_symlink dial_timeout read_timeout
	tls tls_insecure_skip_verify response_header_timeout versions keepalive keepalive_idle_conns write_timeout write_buffer read_buffer request_buffers response_buffers`)

func (b *builder) proxy(s statement, h handler) (answer, bool) {
	a, php := config.NewAction(), h.Transport.Protocol == "fastcgi"
	for _, x := range s.body {
		if !slices.Contains(proxied, x.name()) {
			b.leave(x, noSuch)
		}
		for _, y := range x.body {
			if x.name() == "transport" && !slices.Contains(proxied, y.name()) {
				b.leave(y, noSuch)
			}
		}
	}
	if php {
		a.Type, a.Folder, a.PHPRoot = config.TypePHP, "", h.Transport.Root
		if strings.HasPrefix(a.PHPRoot, "{") { // 跟 root 一樣
			a.PHPRoot = ""
		}
	}
	for i, u := range h.Upstreams {
		if strings.HasPrefix(u.Dial, "unix/") {
			b.leave(s, lang.T("連不到 unix socket，要改用 port"))
			continue
		}
		t, err := config.ParseTarget(u.Dial)
		if err != nil {
			b.leave(s, lang.Wrap(err))
			continue
		}
		a.Targets = append(a.Targets, t.String())
		if w := h.Balancing.Policy.Weights; i < len(w) && w[i] != 1 {
			a.Shares[t.String()] = config.Share{Weight: w[i]}
		}
		if name, ok := moving.ContainerName(t.String()); ok && !b.said[name] {
			b.said[name] = true
			b.leave(s, lang.T("{name}看起來是 container 的名稱，在同一個網路才連得到。連不到的話改成 localhost", name))
		}
	}
	if len(a.Targets) == 0 {
		return answer{}, false
	}
	switch {
	case h.Transport.TLS != nil:
		a.Scheme = "https"
	case slices.Contains(h.Transport.Versions, "h2c"):
		a.Scheme = "h2c"
	}
	return answer{s: s, action: a, options: func(o *config.Options) { b.dialing(s, h, a, o) }}, true
}

// dialing 是跟接到伺服器有關的，整個網域只有一份，照第一個。
func (b *builder) dialing(s statement, h handler, a config.Action, o *config.Options) {
	switch policy := h.Balancing.Policy; policy.Policy {
	case "weighted_round_robin":
		o.Balance = "round_robin"
	case "client_ip_hash":
		o.Balance = "ip_hash"
	case "header", "query", "cookie":
		o.Balance, o.BalanceKey = policy.Policy, policy.Field+policy.Key+policy.Name
	case "":
		if len(a.Targets) > 1 {
			o.Balance = "random" // Caddy 沒有寫的時候是隨機
		}
	default:
		if slices.Contains(config.Balances, policy.Policy) {
			o.Balance = policy.Policy
		} else {
			b.leave(s, noSuch)
		}
	}
	set := func(into *string, value string, ok bool) {
		if ok {
			*into = value
		}
	}
	active, passive := h.Health.Active, h.Health.Passive
	set(&o.WaitFor, span(h.Balancing.Wait), h.Balancing.Wait > 0)
	set(&o.DialTimeout, span(h.Transport.Dial), h.Transport.Dial > 0)
	set(&o.ResponseTimeout, span(max(h.Transport.Response, h.Transport.FastCGIRead)), h.Transport.Response+h.Transport.FastCGIRead > 0)
	set(&o.RetryAfter, span(passive.Duration), passive.Duration > 0)
	if passive.Fails > 0 {
		o.MaxFails = passive.Fails
	}
	codes := []string{}
	for _, n := range passive.Status {
		if n == 5 || n == 429 || n >= 500 {
			codes = append(codes, code(n))
		} else {
			b.leave(s, lang.T("狀態碼要像 503 或 5xx 這樣，可以寫好幾個，只能是 5 開頭的和 429"))
		}
	}
	o.FailStatus = strings.Join(codes, " ")
	if active.URI != "" {
		o.HealthPath = active.URI
		set(&o.HealthEvery, span(active.Interval), active.Interval > 0)
		set(&o.HealthTimeout, span(active.Timeout), active.Timeout > 0)
		set(&o.HealthStatus, code(active.Status), active.Status > 0)
	}
	if h.Transport.TLS != nil {
		o.HostHeader = config.HostTarget // 目標是 https 時，Caddy 預設送目標的位址
		if h.Transport.TLS.Insecure {
			o.VerifyTarget = config.VerifyOff
		}
	}
	var headers struct{ Request, Response *headerOps }
	if h.Headers != nil {
		if err := json.Unmarshal(h.Headers, &headers); err != nil {
			b.leave(s, noSuch)
			return
		}
	}
	requests, ok1 := headers.Request.rules()
	responses, ok2 := headers.Response.rules()
	if !ok1 || !ok2 {
		b.leave(s, noSuch)
	}
	for _, r := range requests {
		if !strings.EqualFold(r.Name, "Host") {
			o.RequestHeaders = append(o.RequestHeaders, r)
			continue
		}
		switch r.Value {
		case "{http.reverse_proxy.upstream.hostport}", "{http.reverse_proxy.upstream.host}":
			o.HostHeader = config.HostTarget
		case "{http.request.host}", "{http.request.hostport}":
			o.HostHeader = config.HostKeep
		default:
			o.HostHeader, o.HostHeaderValue = config.HostCustom, r.Value
		}
	}
	o.ResponseHeaders = append(o.ResponseHeaders, responses...)
}

func hidden(line int) *lang.Text {
	return lang.T("第{line}行會先符合，這一段用不到", line)
}

func code(n int) string {
	if n < 10 {
		return string(rune('0'+n)) + "xx"
	}
	return string([]rune{rune('0' + n/100), rune('0' + n/10%10), rune('0' + n%10)})
}

// finish 把這一層會回答請求的放進網域或規則。
func (b *builder) finish(l *level) {
	site := &b.found.Site
	slices.SortStableFunc(l.all, func(x, y answer) int { // 同一個路徑有好幾條時，Caddy 照指令的種類決定先後
		return slices.Index(responders, x.s.name()) - slices.Index(responders, y.s.name())
	})
	for i := range l.all {
		a := &l.all[i]
		if a.action.HasFolder() && a.action.Folder == "" {
			a.action.Folder = l.root
			if a.action.Type == config.TypePHP && a.action.PHPRoot == "" && strings.HasPrefix(l.root, "/") {
				a.action.PHPRoot = l.root // 之後改了資料夾，PHP 那邊看到的還是一樣
			}
		}
		if a.action.Type == config.TypeFiles {
			a.action.SPA = l.spa
		}
		whole := len(a.places) == 0 && len(a.when) == 0
		if l.at == nil && whole {
			if j := slices.IndexFunc(l.all, func(x answer) bool { return len(x.places) == 0 && len(x.when) == 0 }); j != i {
				if !(a.action.Type == config.TypeFiles && site.Type == config.TypePHP) { // PHP 本來就會給檔案
					b.leave(a.s, hidden(l.all[j].s.line))
				}
				continue
			}
			site.Action = a.action
			if a.options != nil {
				b.dialed = append([]answer{*a}, b.dialed...) // 整個網域的排最前面
			}
			continue
		}
		places, when := a.places, append(slices.Clone(l.when), a.when...)
		if len(places) == 0 {
			places = []place{{path: "/"}}
			if l.at != nil {
				places[0] = *l.at
			}
		} else if l.at != nil && (l.strip || slices.ContainsFunc(places, func(p place) bool { return !strings.HasPrefix(p.path, l.at.path) })) {
			b.leave(a.s, byMatcher)
			continue
		}
		for _, p := range places {
			r := moving.NewRule(p.path)
			r.Exact, r.When, r.Action, r.StripPrefix, r.Rewrite = p.exact, append(r.When, when...), a.action, l.strip && l.rewrite == "", l.rewrite
			if line, ok := b.ruled[r.Key()]; ok {
				b.leave(a.s, hidden(line))
				continue
			}
			b.ruled[r.Key()] = a.s.line
			site.Rules = append(site.Rules, r)
		}
		if a.options != nil {
			b.dialed = append(b.dialed, *a)
		}
	}
}

// share 是整個網域一起的選項：照第一個接到伺服器的，其他不一樣的說出來。
func (b *builder) share() {
	o, sent, fewer := &b.found.Site.Options, 0, false
	for i, a := range b.dialed {
		if i == 0 {
			before := len(o.RequestHeaders) + len(o.ResponseHeaders)
			a.options(o)
			sent = len(o.RequestHeaders) + len(o.ResponseHeaders) - before
			continue
		}
		mine := config.DefaultOptions()
		if a.options(&mine); !sameDialing(mine, *o) {
			b.leave(a.s, wholeOnly)
		}
		fewer = fewer || len(mine.RequestHeaders)+len(mine.ResponseHeaders) < sent
	}
	if fewer {
		b.leave(b.dialed[0].s, spread)
	}
}
func sameDialing(a, b config.Options) bool {
	return a.HostHeader == b.HostHeader && a.HostHeaderValue == b.HostHeaderValue && a.DialTimeout == b.DialTimeout && a.ResponseTimeout == b.ResponseTimeout &&
		a.WaitFor == b.WaitFor && a.VerifyTarget == b.VerifyTarget && a.HealthPath == b.HealthPath && a.FailStatus == b.FailStatus && (a.Balance == b.Balance || a.Balance == config.DefaultOptions().Balance) &&
		!slices.ContainsFunc(a.RequestHeaders, func(h config.HeaderRule) bool { return !slices.Contains(b.RequestHeaders, h) })
}
