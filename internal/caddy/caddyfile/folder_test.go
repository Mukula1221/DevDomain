package caddyfile

import (
	"net/url"
	"strings"
	"testing"

	"devdomain/internal/config"
	"devdomain/internal/host/control"
)

func folderSite(domain, folder string) config.Site {
	s := proxySite(domain, "5173")
	s.Type, s.Folder, s.Browse = config.TypeFiles, folder, true
	return s
}

// 電腦上的資料夾 container 看不到，要請 devdomain-host 讀。sites 裡面的照舊自己讀。
func TestFolderOnComputer(t *testing.T) {
	t.Parallel()
	const folder = `C:\work\我的 {env.DEVDOMAIN_HOST_TOKEN}` // 不能被 Caddy 當成變數換掉
	srv, on := hostProgram(t)
	shop := proxySite("shop.localhost", "5173")
	shop.Rules = []config.Rule{
		{Path: "/docs", StripPrefix: true, Action: folderSite("x", folder).Action},
		{Path: "/guide", StripPrefix: true, Action: folderSite("x", "guide").Action},
		{Path: "/keep", Action: folderSite("x", folder).Action},
	}
	s := startCaddy(t, newConfig(t, folderSite("docs.localhost", folder), shop, folderSite("nofile-page.localhost", folder), folderSite("nofolder-page.localhost", folder)), map[string]string{"guide/index.html": "說明書"}, on)

	want := control.To{Folder: folder, Browse: true}.String()
	for address, path := range map[string]string{s.https("docs.localhost", "/a%20b.txt?x=1"): "/a%20b.txt?x=1", s.https("shop.localhost", "/docs/a.txt"): "/a.txt", s.https("shop.localhost", "/keep/a.txt"): "/keep/a.txt"} {
		if r := s.get(t, address); r.echo.Server != "host" || r.echo.Path != path || r.echo.Header.Get("X-DevDomain-To") != want || r.echo.Header.Get("X-DevDomain-Token") != "secret-token" {
			t.Errorf("%s 要交給 devdomain-host：%+v", address, r.echo)
		}
	}
	if r := s.get(t, s.https("shop.localhost", "/guide/")); r.body != "說明書" {
		t.Errorf("sites 裡面的得到 %d %q", r.status, r.body)
	}
	// 結尾沒有 / 的話，頁面裡的相對位置會少一層
	for _, path := range []string{"/docs", "/guide"} {
		r := s.get(t, s.https("shop.localhost", path+"?x=1"))
		if to, err := url.Parse(r.header.Get("Location")); r.status != 307 || err != nil || to.RequestURI() != path+"/?x=1" {
			t.Errorf("%s 得到 %d %q", path, r.status, r.header.Get("Location"))
		}
	}
	for page, title := range map[string]string{"nofile": "找不到這個檔案", "nofolder": "找不到這個資料夾"} {
		r := s.get(t, s.https(page+"-page.localhost", "/"), "Accept", "text/html")
		if r.status != 404 || !strings.Contains(r.body, "<h1>"+title+"</h1>") || !strings.Contains(r.body, "docs/a&lt;b&gt;.txt 不存在") {
			t.Errorf("%s 的提示頁不對：%d %s", page, r.status, r.body)
		}
	}
	srv.Close()
	if r := s.get(t, s.https("docs.localhost", "/"), "Accept", "text/html"); r.status != 502 || r.header.Get("X-DevDomain-Page") != "nohost" {
		t.Errorf("devdomain-host 沒有在跑時要說明：%d %v", r.status, r.header)
	}
}

// 只用 docker compose 啟動的，沒有 devdomain-host 可以讀電腦上的檔案。
func TestFolderWithoutHostProgram(t *testing.T) {
	t.Parallel()
	s := startCaddy(t, newConfig(t, folderSite("docs.localhost", "/home/me/docs")), nil)
	if r := s.get(t, s.https("docs.localhost", "/"), "Accept", "text/html"); r.status != 502 || r.header.Get("X-DevDomain-Page") != "nohost" {
		t.Errorf("得到 %d %v %s", r.status, r.header, r.body)
	}
}
