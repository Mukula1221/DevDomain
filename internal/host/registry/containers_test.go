package registry

import (
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/lang"
)

func box(name string, port int, domains ...string) Box {
	return Box{Name: name, Image: "nginx", Engine: "docker", Domains: append(domains, name), Port: port, Inside: 80, Running: true, Addrs: []netip.Addr{netip.MustParseAddr(any4), netip.MustParseAddr(any6)}}
}

// named 是每個 container 排到的網域和說明。
func named(r *Registry) string {
	var out []string
	for _, c := range r.State().Containers {
		text := c.Name + "=" + c.Domain
		if c.Note != "" {
			text += "（" + c.Note + "）"
		}
		out = append(out, text)
	}
	return strings.Join(out, "\n")
}

func TestContainerRoutes(t *testing.T) {
	r := open(t)
	set(t, r, everything()...)
	secure, local, stopped := box("vault", 8200), box("mail", 8025), box("old", 9000)
	secure.TLS, stopped.Running = true, false
	local.Addrs = []netip.Addr{netip.MustParseAddr(local4)}
	r.SetContainers([]Box{box("blog-web-1", 8080, "web.blog"), secure, local, stopped, box("shop-cache", 8081)})
	for host, want := range map[string]string{
		"web.blog.localhost": "127.0.0.1:8080", "WEB.blog.localhost:8443": "127.0.0.1:8080", "vault.localhost": "127.0.0.1:8200", "mail.localhost": "127.0.0.1:8025", "old.localhost": "stopped",
		"shop-cache.localhost": "127.0.0.1:8081", // 看起來像 shop 的分支，但是沒有這個分支
		"blog.localhost":       "missing", "api.web.blog.localhost": "missing", "shop.localhost": "127.0.0.1:3000", "shop-gone.localhost": "stopped",
	} {
		if got := reach(r, host); got != want {
			t.Errorf("%s 得到 %s，要的是 %s", host, got, want)
		}
	}
	for host, want := range map[string]bool{"vault.localhost": true, "mail.localhost": false} {
		if to := r.Route(host).Target; to.TLS != want || !to.Container {
			t.Errorf("%s 得到 %+v", host, to)
		}
	}
	if to := r.Route("mail.localhost").Target; len(to.Addrs) != 1 {
		t.Errorf("只開在 127.0.0.1 的不用試別的位址：%v", to.Addrs)
	}
	if got := strings.Join(r.Domains(), " "); got != "shop.localhost api.shop.localhost search.localhost mail.localhost shop-cache.localhost vault.localhost web.blog.localhost" {
		t.Errorf("列出來的網域是 %s", got)
	}
	r.SetContainers(nil)
	if got := reach(r, "vault.localhost"); got != "missing" || len(r.State().Containers) != 0 {
		t.Errorf("拿掉之後得到 %s", got)
	}
}

func TestContainerNames(t *testing.T) {
	r := open(t)
	set(t, r, everything()...)
	chosen, wrong, asleep := box("a", 1, "tool"), box("b", 0), box("web-0", 7, "web.blog")
	chosen.Chosen, wrong.Wrong, asleep.Running = true, lang.T("標籤 devdomain.port 寫的 {port}沒有對外開", "99"), false
	r.SetContainers([]Box{
		box("api-1", 2, "api.shop"), box("shop", 3), box("tool", 4), chosen, wrong, box("shop-fix-cart", 5), box("web-2", 6, "web.blog"), box("web-1", 8, "web.blog"), asleep, box("devdomain", 9),
	})
	want := `api-1=api-1.localhost（api.shop.localhost 已經用掉了，改用 container 的名稱）
b=（標籤 devdomain.port 寫的 99 沒有對外開）
devdomain=（devdomain.localhost 已經用掉了，所以沒有網域）
shop=（shop.localhost 已經用掉了，所以沒有網域）
shop-fix-cart=（shop-fix-cart.localhost 已經用掉了，所以沒有網域）
tool=（tool.localhost 已經用掉了，所以沒有網域）
a=tool.localhost
web-0=web-0.localhost（web.blog.localhost 已經用掉了，改用 container 的名稱）
web-2=web-2.localhost（web.blog.localhost 已經用掉了，改用 container 的名稱）
web-1=web.blog.localhost`
	if got := named(r); got != want {
		t.Errorf("得到\n%s\n要的是\n%s", got, want)
	}
	if note := r.State().Said(lang.English).Containers[1].Note; strings.ContainsAny(note, "標籤") {
		t.Errorf("換語言之後是 %q", note)
	}
}

// 平常的 port 由我們接手時，從 127.0.0.1 連會連到專案，不是 container。
func TestContainerOnHeldPort(t *testing.T) {
	r := open(t)
	set(t, r, server("/w/shop", "", "web", 3000, 1, any4))
	r.SetContainers([]Box{box("blog", 3000)})
	if got := reach(r, "blog.localhost"); got != "127.0.0.2:3000" {
		t.Errorf("得到 %s", got)
	}
}

// WSL 用鏡像網路時，container 先開了同一個 port，我們就接不了手，而且查不到是誰。
func TestContainerTakesTheUsualPort(t *testing.T) {
	r := open(t)
	web := server("/w/shop", "", "web", 3001, 1)
	web.Given = true // 從 DevDomain 啟動的，平常的 port 要接過去
	set(t, r, web)
	if err := edit(t, r, "shop", func(p *Project) { p.Servers[0].Port = 3000 }); err != nil {
		t.Fatal(err)
	}
	r.SetContainers([]Box{box("blog", 3000)})
	r.SetBlocked(map[int]bool{3000: true})
	if got := r.State().Projects[0].Conflicts; len(got) != 1 || got[0].By != "container（blog）" || got[0].PID != 0 {
		t.Errorf("要說是哪個 container：%+v", got)
	}
	if got := reach(r, "blog.localhost"); got != "127.0.0.1:3000" {
		t.Errorf("我們沒有接手，照平常的位址連，得到 %s", got)
	}
	r.SetContainers(nil)
	if got := r.State().Projects[0].Conflicts; len(got) != 1 || got[0].By != "別的程式" {
		t.Errorf("container 停了，得到 %+v", got)
	}
}

func TestContainerSettings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "projects.json")
	if err := os.WriteFile(file, []byte(`{"schema":1,"settings":{"checkEvery":"1s","keepChoice":"30s","rememberAfter":"10s","containerEvery":"很久","containerKeep":"-1m"},"projects":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	if on, every, keep, wait := r.Watching(); on || every != 10*time.Second || keep != 10*time.Minute || wait != 10*time.Second {
		t.Errorf("沒有寫的和寫錯的要用預設值，而且預設不打開：%v %v %v %v", on, every, keep, wait)
	}
	for field, change := range map[string]func(*Settings){
		"host.containerEvery": func(s *Settings) { s.ContainerEvery = "1s" },
		"host.containerKeep":  func(s *Settings) { s.ContainerKeep = "48h" },
		"host.containerWait":  func(s *Settings) { s.ContainerWait = "0s" },
	} {
		s := r.State().Settings
		change(&s)
		var problems config.Problems
		if err := r.SaveSettings(s); !errors.As(err, &problems) || problems[0].Field != field {
			t.Errorf("%s 沒有擋下來：%v", field, err)
		}
	}
	s := r.State().Settings
	s.Containers, s.ContainerEvery, s.ContainerKeep = true, "30s", "0s"
	if err := r.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if on, every, keep, _ := r.Watching(); !on || every != 30*time.Second || keep != 0 {
		t.Errorf("存進去的是 %v %v %v", on, every, keep)
	}
}
