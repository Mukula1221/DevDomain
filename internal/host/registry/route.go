package registry

import (
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Kind 是一個網址查出來的結果。
type Kind int

const (
	Missing Kind = iota // 沒有這個網域
	Found
	Stopped  // 有這個專案，但是 server 沒有在跑
	Off      // 使用者關掉了
	Starting // 從 DevDomain 啟動，還沒準備好
)

// Target 是真正的 server。Addrs 依序試。
type Target struct {
	At    // 是誰的。沒在跑的也知道
	Addrs []string
	TLS   bool

	Remote  *url.URL // 別台主機，有值時不看 Addrs
	AnyCert bool     // 不檢查別台主機的憑證

	Container bool // docker 或 podman 開的，沒有專案，At 是空的
}

type Route struct {
	Kind   Kind
	Target Target
}

// Port 是要接手的平常 port。
type Port struct {
	Number   int
	Target   Target
	Redirect string // 用瀏覽器打開時要轉到哪個網域，空白代表不轉
	wanted   bool   // 一定要接過來，接不了手就要說明
	project  string
	from     Running // 接到哪一個，別台主機的話是空的
}

func (x Running) everywhere() bool {
	return slices.ContainsFunc(x.Addrs, netip.Addr.IsUnspecified)
}

// Target 是要從哪個位址連到這個 server。
func (r *Registry) Target(x Running) Target {
	port := strconv.Itoa(x.Port)
	if x.everywhere() {
		// 127.0.0.1 可能已經被我們接手，從那裡連會連到自己
		host := "127.0.0.1"
		if r.shares {
			host = "127.0.0.2"
		}
		return Target{At: x.at(), Addrs: []string{net.JoinHostPort(host, port)}, TLS: x.TLS}
	}
	addrs := slices.Clone(x.Addrs)
	slices.SortStableFunc(addrs, func(a, b netip.Addr) int { return rank(a) - rank(b) })
	out := Target{At: x.at(), TLS: x.TLS}
	for _, a := range addrs {
		out.Addrs = append(out.Addrs, net.JoinHostPort(a.String(), port))
	}
	return out
}

func rank(a netip.Addr) int {
	switch {
	case a.IsLoopback() && a.Is4():
		return 0
	case a.IsLoopback():
		return 1
	}
	return 2
}

// current 是目前使用哪一份。chosen 代表是使用者選的，不是自動決定的。
func (r *Registry) current(p Project) (copy string, chosen bool) {
	if c, ok := r.picked[p.ID]; ok && r.up(p.ID, c.copy) {
		return c.copy, true
	}
	all := r.of(p.ID)
	if len(all) == 0 {
		// 還沒有任何一份在跑，就看正在啟動的
		i := slices.IndexFunc(r.jobs, func(j Job) bool { return !j.Failed && j.Project == p.ID })
		if _, main := r.job(p.ID, "", ""); i >= 0 && !main {
			return r.jobs[i].Copy, false
		}
		return "", false
	}
	if slices.ContainsFunc(all, func(x Running) bool { return x.Place.Copy == "" }) {
		return "", false
	}
	return slices.MinFunc(all, byStart).Place.Copy, false
}

func byStart(a, b Running) int {
	if a.Process.Started != b.Process.Started {
		if a.Process.Started < b.Process.Started {
			return -1
		}
		return 1
	}
	return a.Port - b.Port
}

// pick 找出某一份的某個 server。同一份開了兩次時，用開在平常 port 的，不然用最早開的。
// 這一份沒有開就用主資料夾的。anyone 代表主資料夾也沒有時，用任何一份的都可以。
func (r *Registry) pick(p Project, copy string, s Server, anyone bool) (Running, bool) {
	all := slices.DeleteFunc(r.of(p.ID), func(x Running) bool { return x.Place.Server != s.Path })
	slices.SortFunc(all, func(a, b Running) int {
		if usual := (b.Port == s.Port); usual != (a.Port == s.Port) {
			if usual {
				return 1
			}
			return -1
		}
		return byStart(a, b)
	})
	for _, want := range []string{copy, ""} {
		if i := slices.IndexFunc(all, func(x Running) bool { return x.Place.Copy == want }); i >= 0 {
			return all[i], true
		}
	}
	if anyone && len(all) > 0 {
		return slices.MinFunc(all, byStart), true
	}
	return Running{}, false
}

// owner 從 shop 或 shop-fix-cart 找出專案和哪一份。fixed 代表網址指定了哪一份，不會跟著切換。
func (r *Registry) owner(name string) (p Project, copy string, fixed, ok bool) {
	for _, p := range r.data.Projects {
		if p.Name == name {
			copy, _ := r.current(p)
			return p, copy, false, true
		}
	}
	for _, x := range r.data.Projects {
		if rest, found := strings.CutPrefix(name, x.Name+"-"); found && len(x.Name) > len(p.Name) {
			p, copy, ok = x, rest, true
		}
	}
	return p, CopyName(copy), true, ok
}

// split 把 api.shop-fix-cart.localhost 拆成 api 和 shop-fix-cart。
func split(host string) (label, name string, ok bool) {
	name, ok = strings.CutSuffix(strings.ToLower(host), ".localhost")
	if a, b, two := strings.Cut(name, "."); two {
		label, name = a, b
	}
	return label, name, ok
}

func hostPort(s string) (host string, port int) {
	host = s
	if h, p, err := net.SplitHostPort(s); err == nil {
		host = h
		port, _ = strconv.Atoi(p)
	}
	return strings.ToLower(strings.Trim(host, "[]")), port
}

func isLocal(host string) bool {
	ip, err := netip.ParseAddr(host)
	return host == "localhost" || (err == nil && ip.IsLoopback())
}

// Route 找出一個網址現在接到哪裡。host 可以帶 port。
func (r *Registry) Route(host string) Route {
	r.mu.RLock()
	defer r.mu.RUnlock()
	host, port := hostPort(host)
	if isLocal(host) {
		for _, p := range r.ports() {
			if p.Number == port {
				return Route{Found, p.Target}
			}
		}
		return Route{Kind: Missing}
	}
	route := r.routeOfProject(host)
	if route.Kind == Missing || route.Kind == Stopped { // 排網域的時候，專案在用的已經跳過了
		if c, ok := r.container(host); ok {
			return r.routeOf(c)
		}
	}
	return route
}

func (r *Registry) routeOfProject(host string) Route {
	label, name, ok := split(host)
	if !ok {
		return Route{Kind: Missing}
	}
	p, copy, fixed, ok := r.owner(name)
	if !ok {
		return Route{Kind: Missing}
	}
	i := slices.IndexFunc(p.Servers, func(s Server) bool { return s.Label == label })
	if i < 0 {
		return Route{Kind: Missing}
	}
	return r.reach(p, copy, fixed, p.Servers[i])
}

// PageOf 是這個網域的網頁現在是誰回答的。
func (r *Registry) PageOf(host string) At {
	host, _ = hostPort(host)
	r.mu.RLock()
	to, linked := r.links[host]
	r.mu.RUnlock()
	if linked {
		return r.RouteTo(to.project, to.server).Target.At
	}
	return r.Route(host).Target.At
}

// link 是自己新增的網域接到哪個專案的哪個 server。
type link struct{ project, server string }

const maxLinks = 500 // 萬用網域可能有很多個名稱，太多就重新記

// Link 記住使用者打開的網域是哪個專案的。頁面呼叫 localhost:5000 時才知道要改送到哪裡，後端也才知道頁面平常的網址。
func (r *Registry) Link(host, id, server string) {
	host, _ = hostPort(host)
	to := link{id, server}
	r.mu.RLock()
	known := r.links[host] == to
	r.mu.RUnlock()
	if known {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.links) >= maxLinks {
		clear(r.links)
	}
	r.links[host] = to
}

// RouteTo 找出專案的某個 server 現在接到哪裡，跟著切換。
func (r *Registry) RouteTo(id, server string) Route {
	r.mu.RLock()
	defer r.mu.RUnlock()
	i := r.index(id)
	if i < 0 {
		return Route{Kind: Stopped} // 從清單移除了。再開一次 server 就會回來，編號不會變
	}
	p := r.data.Projects[i]
	j := p.server(server)
	if j < 0 {
		return Route{Kind: Stopped}
	}
	copy, _ := r.current(p)
	return r.reach(p, copy, false, p.Servers[j])
}

// Linked 是不是接到某個專案的網域。
func (r *Registry) Linked(host string) bool {
	host, _ = hostPort(host)
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.links[host]
	return ok
}

// page 找出一個網域是哪個專案的哪個 server。name 是同一個專案的其他網域用的名稱。
func (r *Registry) page(host string) (p Project, name string, s Server, ok bool) {
	at := func(p Project, name string, j int) (Project, string, Server, bool) {
		if j < 0 {
			return p, name, Server{}, false
		}
		return p, name, p.Servers[j], true
	}
	if to, linked := r.links[host]; linked {
		if i := r.index(to.project); i >= 0 {
			p = r.data.Projects[i]
			return at(p, p.Name, p.server(to.server))
		}
	}
	label, name, ok := split(host)
	p, _, _, found := r.owner(name)
	if !ok || !found {
		return p, name, s, false
	}
	return at(p, name, slices.IndexFunc(p.Servers, func(s Server) bool { return s.Label == label }))
}

// reach 是某個 server 現在接到哪裡。fixed 代表網址指定了哪一份，不會跟著切換。
func (r *Registry) reach(p Project, copy string, fixed bool, s Server) Route {
	at := Target{At: At{p.ID, copy, s.Path}}
	if p.Off {
		return Route{Off, at}
	}
	own := slices.ContainsFunc(r.of(p.ID), func(x Running) bool { return x.Place.Copy == copy && x.Place.Server == s.Path })
	if s.Away && !(fixed && copy != "" && own) { // 分支自己有開的話，分支的網址用自己的
		return Route{Found, s.remote()}
	}
	starting := func(copy, server string) bool { _, ok := r.job(p.ID, copy, server); return ok }
	if fixed && !r.alive(p.ID, copy) {
		if starting(copy, "") {
			return Route{Starting, at}
		}
		return Route{Stopped, at}
	}
	if x, ok := r.pick(p, copy, s, !fixed); ok {
		return Route{Found, r.Target(x)}
	}
	if starting(copy, s.Path) || starting("", s.Path) {
		return Route{Starting, at}
	}
	return Route{Stopped, at}
}

// Ports 是要接手的平常 port。
func (r *Registry) Ports() []Port {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.ports()
}

func (r *Registry) ports() []Port {
	var out []Port
	for _, p := range r.data.Projects {
		if p.Off {
			continue
		}
		copy, chosen := r.current(p)
		for _, s := range p.Servers {
			entry := Port{Number: s.Port, wanted: true, project: p.ID}
			if s.Away {
				entry.Target = s.remote()
			} else {
				x, ok := r.pick(p, copy, s, false)
				if !ok {
					continue
				}
				usual := x.Port == s.Port
				switch {
				case usual && x.everywhere() && r.shares: // 為了 https 和自動轉址
				case !usual && chosen: // 為了讓平常的 port 接到選的那一份
				case !usual && x.Given && x.Place.Copy == "": // 主資料夾從 DevDomain 啟動，用的是臨時的 port
				default:
					// 沒選過就不佔住平常的 port，不然主資料夾的 server 會開不起來
					continue
				}
				entry.Target, entry.wanted, entry.from = r.Target(x), !usual, x
			}
			if p.Redirect && s.Label == "" {
				entry.Redirect = p.Name + ".localhost"
			}
			out = append(out, entry)
		}
	}
	// 兩個專案平常用同一個 port 時，真的開在那個 port 的優先
	slices.SortStableFunc(out, func(a, b Port) int {
		if a.wanted != b.wanted {
			if a.wanted {
				return 1
			}
			return -1
		}
		return a.Number - b.Number
	})
	seen := map[int]bool{}
	return slices.DeleteFunc(out, func(p Port) bool {
		again := seen[p.Number]
		seen[p.Number] = true
		return again
	})
}

// Origin 換成那個頁面平常的網址。後端通常只認得平常的網址。
func (r *Registry) Origin(origin string) string {
	u, err := url.Parse(origin)
	if err != nil {
		return origin
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	host, port := hostPort(u.Host)
	usual := func(port int) string { return "http://localhost:" + strconv.Itoa(port) }
	if isLocal(host) {
		for _, p := range r.data.Projects {
			if slices.ContainsFunc(p.Servers, func(s Server) bool { return s.Port == port }) {
				return origin
			}
		}
		for _, x := range r.running() {
			if x.Port != port {
				continue
			}
			if _, s, ok := r.owned(x); ok {
				return usual(s.Port)
			}
		}
		return origin
	}
	_, _, s, ok := r.page(host)
	if !ok {
		return origin
	}
	return usual(s.Port)
}

func domain(label, name string) string {
	if label != "" {
		name = label + "." + name
	}
	return name + ".localhost"
}

func copyDomain(p Project, copy string) string {
	if copy == "" {
		copy = mainKey
	}
	return p.Name + "-" + copy
}

// Domains 是目前有的網域，在跑的專案排前面。關掉的不算，打開只會看到「暫停中」。
func (r *Registry) Domains() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var active, idle []string
	for _, p := range r.data.Projects {
		if p.Off {
			continue
		}
		list := &idle
		if len(r.of(p.ID)) > 0 || slices.ContainsFunc(p.Servers, func(s Server) bool { return s.Away }) {
			list = &active
		}
		for _, s := range p.Servers {
			*list = append(*list, domain(s.Label, p.Name))
		}
	}
	for _, c := range r.containers {
		if c.Running && c.Domain != "" {
			active = append(active, c.Domain)
		}
	}
	return append(active, idle...)
}

// Rewrites 是某個頁面裡，localhost:port 要改送到哪個網域。
func (r *Registry) Rewrites(host string) map[string]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := map[string]string{}
	host, _ = hostPort(host)
	own, name, here, ok := r.page(host)
	if !ok {
		return out
	}
	add := func(port int, domain string) {
		for _, h := range []string{"localhost", "127.0.0.1", "[::1]"} {
			key := h + ":" + strconv.Itoa(port)
			if _, taken := out[key]; !taken {
				out[key] = domain
			}
		}
	}
	add(here.Port, host) // 頁面自己的網域，可能是使用者另外取的
	// 先放自己的，兩個專案平常用同一個 port 時才會連到自己的
	for _, s := range own.Servers {
		add(s.Port, domain(s.Label, name))
	}
	for _, p := range r.data.Projects {
		if p.Off || p.ID == own.ID {
			continue
		}
		for _, s := range p.Servers {
			add(s.Port, domain(s.Label, p.Name))
		}
	}
	for _, x := range r.running() {
		if p, s, ok := r.owned(x); ok && !p.Off {
			add(x.Port, domain(s.Label, copyDomain(p, x.Place.Copy)))
		}
	}
	return out
}
