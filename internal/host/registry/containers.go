package registry

import (
	"cmp"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"time"

	"devdomain/internal/config"
	"devdomain/lang"
)

// Box 是 docker 或 podman 開的一個網站，還沒有排網域。
type Box struct {
	Name, Image, Engine string
	Domains             []string // 想要的網域，不含 .localhost，前面的優先
	Chosen              bool     // 第一個是使用者用標籤指定的
	Port, Inside        int      // 對外的和 container 裡面的
	Addrs               []netip.Addr
	TLS, Running        bool
	Wrong               *lang.Text // 標籤哪裡寫錯
}

// Container 是畫面和指令要的資料。
type Container struct {
	Name    string `json:"name"`
	Image   string `json:"image"`
	Engine  string `json:"engine"` // docker 或 podman
	Domain  string `json:"domain"` // 空白是沒有網域
	Port    int    `json:"port"`   // 對外的 port。標籤寫錯、不知道是哪一個時是 0
	Inside  int    `json:"inside"` // container 裡面的 port
	TLS     bool   `json:"tls"`
	Running bool   `json:"running"`
	Note    string `json:"note"` // 標籤寫錯，或名稱被用掉了

	note  *lang.Text
	addrs []netip.Addr
}

// SetContainers 更新現在有哪些 container，替每一個排網域。
func (r *Registry) SetContainers(list []Box) {
	r.diskMu.Lock()
	disk := r.disk // 每次都是整個換掉，不會改裡面的內容
	r.diskMu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	list = slices.Clone(list)
	no := func(ok bool) int {
		if ok {
			return 0
		}
		return 1
	}
	// 在跑的先選，再來是使用者指定的
	slices.SortStableFunc(list, func(a, b Box) int {
		return cmp.Or(no(a.Running)-no(b.Running), no(a.Chosen)-no(b.Chosen), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Engine, b.Engine))
	})
	r.containers = []Container{}
	for _, b := range list {
		c := Container{Name: b.Name, Image: b.Image, Engine: b.Engine, Port: b.Port, Inside: b.Inside, TLS: b.TLS, Running: b.Running, note: b.Wrong, addrs: b.Addrs}
		if b.Port != 0 && len(b.Domains) > 0 {
			i := slices.IndexFunc(b.Domains, func(name string) bool {
				_, taken := r.container(name + ".localhost")
				return !taken && !r.claimed(name, disk)
			})
			first := b.Domains[0] + ".localhost"
			switch {
			case i < 0:
				c.note = cmp.Or(c.note, lang.T("{domain}已經用掉了，所以沒有網域", first))
			case i > 0:
				c.note = cmp.Or(c.note, lang.T("{domain}已經用掉了，改用 container 的名稱", first))
				fallthrough
			default:
				c.Domain = b.Domains[i] + ".localhost"
			}
		}
		if c.note != nil {
			c.Note = c.note.String()
		}
		r.containers = append(r.containers, c)
	}
	slices.SortFunc(r.containers, func(a, b Container) int {
		return cmp.Or(cmp.Compare(cmp.Or(a.Domain, a.Name), cmp.Or(b.Domain, b.Name)), cmp.Compare(a.Engine, b.Engine))
	})
}

// claimed 是專案已經在用的網域，沒有在跑也算。
func (r *Registry) claimed(name string, disk map[string]onDisk) bool {
	if name == reserved {
		return true
	}
	label, name, _ := split(name + ".localhost")
	p, copy, fixed, ok := r.owner(name)
	if !ok || !slices.ContainsFunc(p.Servers, func(s Server) bool { return s.Label == label }) {
		return false
	}
	// shop 專案也會認 shop-cache 這種名稱，以為是 cache 這個分支。真的有這個分支才算
	return !fixed || copy == "" || r.alive(p.ID, copy) || slices.ContainsFunc(disk[p.ID].folders, func(f Folder) bool { return f.Key == copy })
}

func (r *Registry) container(host string) (Container, bool) {
	i := slices.IndexFunc(r.containers, func(c Container) bool { return c.Domain == host })
	if i < 0 {
		return Container{}, false
	}
	return r.containers[i], true
}

// ContainerOn 是哪個 container 對外開著這個 port，沒有是 nil。只知道是網站的那一個 port。
func (r *Registry) ContainerOn(port int) *lang.Text {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.containerOn(port)
}

func (r *Registry) containerOn(port int) *lang.Text {
	i := slices.IndexFunc(r.containers, func(c Container) bool { return c.Running && c.Port == port })
	if i < 0 {
		return nil
	}
	return lang.T("container（{name}）", r.containers[i].Name)
}

// routeOf 是 container 的網域現在接到哪裡。
func (r *Registry) routeOf(c Container) Route {
	if !c.Running {
		return Route{Stopped, Target{Container: true}}
	}
	return Route{Found, Target{Container: true, TLS: c.TLS, Addrs: r.published(c.addrs, c.Port)}}
}

// Published 是要從哪些位址連到 container 對外開的 port。
func (r *Registry) Published(hosts []netip.Addr, port int) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.published(hosts, port)
}

func (r *Registry) published(hosts []netip.Addr, port int) (out []string) {
	// 平常的 port 被我們接手時，從 127.0.0.1 連會連到自己
	held := r.shares && slices.ContainsFunc(r.ports(), func(p Port) bool { return p.Number == port && !r.blocked[port] })
	hosts = slices.Clone(hosts)
	slices.SortStableFunc(hosts, func(a, b netip.Addr) int { return rank(a) - rank(b) })
	for _, a := range hosts {
		host := a.String()
		switch {
		case a.IsUnspecified() && a.Is4() && held:
			host = "127.0.0.2"
		case a.IsUnspecified() && a.Is4():
			host = "127.0.0.1"
		case a.IsUnspecified():
			host = "::1"
		}
		out = append(out, net.JoinHostPort(host, strconv.Itoa(port)))
	}
	return out
}

// Watching 是要不要看 container，和多久看一次、停掉的留多久、指令最多等多久。
func (r *Registry) Watching() (on bool, every, keep, wait time.Duration) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s := r.data.Settings // 讀進來和存進來時都檢查過了
	every, _ = config.ParseDuration(s.ContainerEvery)
	keep, _ = config.ParseDuration(s.ContainerKeep)
	wait, _ = config.ParseDuration(s.ContainerWait)
	return s.Containers, every, keep, wait
}
