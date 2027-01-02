package containers

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// sample 是真的指令印出來的，名稱和 image 換成範例。
func sample(t *testing.T, file, program string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	list, err := parse(program, string(b))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range list {
		line := fmt.Sprintf("%s %s %v", c.Engine, c.Name, c.Domains())
		for _, p := range c.Ports {
			line += fmt.Sprintf(" %d→%d%v", p.Outside, p.Inside, p.Hosts)
		}
		var asks []int
		for _, p := range c.Asks() {
			asks = append(asks, p.Outside)
		}
		out = append(out, line+fmt.Sprint(" 問 ", asks))
	}
	return strings.Join(out, "\n")
}

func TestRealOutput(t *testing.T) {
	for _, c := range []struct{ file, program, want string }{
		{"docker-29.10.txt", "docker", `docker blog [my-blog blog] 32768→3000[0.0.0.0 ::] 問 [32768]
docker shop-db-1 [db.shop shop-db-1] 5432→5432[0.0.0.0 ::] 問 []
docker shop-web-1 [web.shop shop-web-1] 8080→80[127.0.0.1] 8443→443[0.0.0.0 ::] 9000→9000[0.0.0.0 ::] 9001→9001[0.0.0.0 ::] 9002→9002[0.0.0.0 ::] 問 [8080 8443 9000 9001 9002]
docker shop-worker-1 [worker.shop shop-worker-1] 問 []`},
		{"podman-6.2.txt", "podman", `podman shop-db-1 [db.shop shop-db-1] 21112→5432[0.0.0.0] 問 []
podman shop-web-1 [web.shop shop-web-1] 21110→80[127.0.0.1] 21111→81[0.0.0.0] 問 [21110 21111]
podman blog [blog] 21113→3000[0.0.0.0] 21115→8000[0.0.0.0] 21116→8001[0.0.0.0] 問 [21113]`},
	} {
		if got := sample(t, c.file, c.program); got != c.want {
			t.Errorf("%s 得到\n%s\n要的是\n%s", c.file, got, c.want)
		}
	}
}

func line(name, ports, project, service, once, domain, port, enable, test string) string {
	return fmt.Sprintf(`["id-%s",%q,"nginx",%q,%q,%q,%q,%q,%q,%q,%q]`, name, name, ports, project, service, once, domain, port, enable, test)
}

func one(t *testing.T, text string) Container {
	t.Helper()
	list, err := parse("docker", text)
	if err != nil || len(list) != 1 {
		t.Fatalf("得到 %v %v", list, err)
	}
	return list[0]
}

func TestDomains(t *testing.T) {
	for _, c := range []struct{ project, service, once, domain, want, wrong string }{
		{"shop", "web", "False", "", "web.shop my-box-1", ""},
		{"My_Shop", "web_api", "False", "", "web-api.my-shop my-box-1", ""},
		{"shop", "web", "True", "", "my-box-1", ""}, // docker compose run 臨時開的
		{"", "", "", " Shop.localhost ", "shop my-box-1", ""},
		{"shop", "web", "False", "api.shop", "api.shop web.shop my-box-1", ""},
		{"", "", "", "a.b.shop", "my-box-1", "格式錯誤"},
		{"", "", "", "shop.test/x", "my-box-1", "「shop.test/x」格式錯誤"},
		{"", "", "", "-shop", "my-box-1", "格式錯誤"},
	} {
		got := one(t, line("My_Box.1", "0.0.0.0:80->80/tcp", c.project, c.service, c.once, c.domain, "", "", ""))
		if names := strings.Join(got.Domains(), " "); names != c.want {
			t.Errorf("%+v 得到 %s", c, names)
		}
		if why := got.Wrong(); (why == nil) != (c.wrong == "") || (why != nil && !strings.Contains(why.String(), c.wrong)) {
			t.Errorf("%+v 的說明是 %v", c, why)
		}
	}
}

func TestPorts(t *testing.T) {
	c := one(t, line("web", ":::8080->80/tcp, 192.168.1.5:9000->9000/tcp, 443/tcp, 0.0.0.0:53->53/udp", "", "", "", "", "443", "", ""))
	if len(c.Ports) != 2 || c.Ports[0].Hosts[0].String() != "::" || c.Ports[1].Hosts[0].String() != "192.168.1.5" {
		t.Errorf("得到 %+v", c.Ports)
	}
	if len(c.Asks()) != 0 || !strings.Contains(c.Wrong().String(), "443 未對外開放") {
		t.Errorf("指定的 port 沒有對外開，要說明：%v %v", c.Asks(), c.Wrong())
	}
	c = one(t, line("db", "0.0.0.0:15432->5432/tcp", "", "", "", "", "5432", "", ""))
	if asks := c.Asks(); len(asks) != 1 || asks[0].Outside != 15432 {
		t.Errorf("使用者指定了，資料庫的 port 也要問：%v", asks)
	}
}

func TestIgnored(t *testing.T) {
	text := strings.Join([]string{
		line("off", "0.0.0.0:80->80/tcp", "", "", "", "", "", "false", ""), line("ryuk", "0.0.0.0:81->8080/tcp", "", "", "", "", "", "", "true"),
		line("on,web/alias", "0.0.0.0:82->80/tcp", "", "", "", "", "", "true", ""),
	}, "\n")
	list, err := parse("docker", text)
	if err != nil || len(list) != 1 || list[0].Name != "on" {
		t.Errorf("得到 %+v %v", list, err)
	}
	if _, err := parse("docker", "Cannot connect"); err == nil {
		t.Error("看不懂要說，不能當成沒有 container")
	}
	if _, err := List(t.Context(), "no-such-engine"); err != ErrMissing {
		t.Errorf("沒有安裝得到 %v", err)
	}
	if !slices.IsSorted(notWeb) {
		t.Error("照順序排，才看得出有沒有重複")
	}
}
