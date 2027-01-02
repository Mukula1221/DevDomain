package gate

import (
	"net/http"
	"testing"

	"devdomain/internal/host/control"
)

// 圖片這些檔案直接給，其他的說要交給哪一支 PHP。程式碼不能送出去。
func TestPHPFolder(t *testing.T) {
	root := files(t, map[string]string{
		"index.php": "<?php secret", "style.css": "body{}", "admin/index.php": "<?php secret", "docs/index.html": "說明", "我的/index.php": "<?php secret", ".env": "SECRET=1", "vendor/a.txt": "a", "old.php.bak": "<?php secret",
	})
	k := open(t, 443)
	get := func(folder, path string) (*http.Response, string) {
		t.Helper()
		return send(t, "GET", k.data.URL+path, "shop.localhost", control.ToHeader, control.To{Folder: folder, PHP: true}.String())
	}
	for path, want := range map[string]struct {
		run, body, to string
	}{
		"/":                    {run: "/index.php"},
		"/products/12":         {run: "/index.php"},
		"/admin/":              {run: "/admin/index.php"},
		"/admin":               {to: "admin/"},
		"/%E6%88%91%E7%9A%84/": {run: "/%E6%88%91%E7%9A%84/index.php"},
		"/style.css":           {body: "body{}"},
		"/docs/":               {body: "說明"},
		"/vendor/":             {run: "/index.php"},
		"/.env":                {run: "/index.php"},
		"/INDEX.PHP":           {run: "/index.php"},
		"/index.php.":          {run: "/index.php"},
		"/index.php%20":        {run: "/index.php"},
		"/index.php::$DATA":    {run: "/index.php"},
		"/old.php.bak":         {run: "/index.php"},
	} {
		res, body := get(root, path)
		if res.Header.Get(control.RunHeader) != want.run || body != want.body || res.Header.Get("Location") != want.to {
			t.Errorf("%s 得到 %d %v %q", path, res.StatusCode, res.Header, body)
		}
	}
	empty := files(t, map[string]string{"a.txt": "a"})
	if res, body := get(empty, "/"); res.StatusCode != 404 || res.Header.Get(PageHeader) != "nofile" || res.Header.Get(control.RunHeader) != "" {
		t.Errorf("沒有 index.php 時要說，得到 %d %q", res.StatusCode, body)
	}
	if res, _ := get(empty+"-gone", "/"); res.Header.Get(PageHeader) != "nofolder" {
		t.Errorf("找不到資料夾時要說，得到 %v", res.Header)
	}
}
