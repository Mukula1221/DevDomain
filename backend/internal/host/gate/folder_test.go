package gate

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"devdomain/internal/host/control"
	"devdomain/lang"
)

// files 建一個資料夾，名稱用 / 結尾的是空的資料夾。
func files(t *testing.T, all map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range all {
		file := filepath.Join(root, filepath.FromSlash(name))
		if strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(file, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// 給檔案的規則跟 Caddy 的 file_server 一樣。
func TestFolder(t *testing.T) {
	root := files(t, map[string]string{
		"index.html": "首頁", "app.js": "let a", "報表 1.txt": "內容", "big.bin": strings.Repeat("0123456789", 100),
		"sub/index.html": "裡面", "list/b.txt": "b", "list/A.txt": "a", "list/zoo/x.txt": "x", "list/.env": "SECRET=1", "list/100% & #1.txt": "x", ".git/config": "x", "empty/": "",
	})
	k := open(t, 443)
	get := func(to control.To, path string, headers ...string) (*http.Response, string) {
		t.Helper()
		to.Folder = root
		return send(t, "GET", k.data.URL+path, "docs.localhost", append([]string{control.ToHeader, to.String()}, headers...)...)
	}
	plain, list, spa := control.To{}, control.To{Browse: true}, control.To{SPA: true}
	for name, c := range map[string]struct {
		to     control.To
		path   string
		status int
		body   string
	}{
		"首頁":         {plain, "/", 200, "首頁"},
		"首頁的檔名":      {plain, "/index.html", 200, "首頁"},
		"中文和空白的檔名":   {plain, "/" + url.PathEscape("報表 1.txt"), 200, "內容"},
		"裡面的首頁":      {plain, "/sub/", 200, "裡面"},
		"沒有這個檔案":     {plain, "/no.txt", 404, "/no.txt"},
		"沒有首頁，也不列出來": {plain, "/list/", 404, "index.html"},
		"往外走":        {list, "/list/../../../etc/passwd", 404, ""},
		"往外走，用編碼藏起來": {list, "/..%2f..%2fetc%2fpasswd", 404, ""},
		"往外走，用反斜線":   {list, `/..%5c..%5cWindows%5cwin.ini`, 404, ""},
		"點開頭的檔案":     {list, "/list/.env", 404, ""},
		"點開頭的資料夾":    {list, "/.git/config", 404, ""},
		"找不到就給首頁":    {spa, "/orders/12", 200, "首頁"},
		"找不到就給首頁，有這個檔案時還是給檔案": {spa, "/app.js", 200, "let a"},
		"找不到就給首頁，點開頭的也不給看":    {spa, "/.git/config", 200, "首頁"},
	} {
		if res, body := get(c.to, c.path); res.StatusCode != c.status || !strings.Contains(body, c.body) || strings.Contains(body, "SECRET") {
			t.Errorf("%s：得到 %d %q", name, res.StatusCode, body)
		}
	}

	res, _ := get(plain, "/app.js")
	if got := res.Header.Get("Content-Type"); got != "text/javascript; charset=utf-8" || res.Header.Get("Cache-Control") != "no-cache" {
		t.Errorf("類型要固定，也要請瀏覽器每次來問：%v", res.Header)
	}
	if res, _ := get(plain, "/app.js", "If-Modified-Since", res.Header.Get("Last-Modified")); res.StatusCode != 304 {
		t.Errorf("沒有改過的不用再傳一次，得到 %d", res.StatusCode)
	}
	if res, body := get(plain, "/big.bin", "Range", "bytes=10-14"); res.StatusCode != 206 || body != "01234" {
		t.Errorf("影片要能只拿一段，得到 %d %q", res.StatusCode, body)
	}
	// 不能用永久轉址，瀏覽器會一直記著。之後同一個網域改接別的伺服器，/list 就打不開了
	if res, _ := get(list, "/list?a=1"); res.StatusCode != 307 || res.Header.Get("Location") != "list/?a=1" {
		t.Errorf("資料夾結尾要有 /，裡面的相對位置才會對，得到 %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	if res, _ := send(t, "POST", k.data.URL, "docs.localhost", control.ToHeader, control.To{Folder: root}.String()); res.StatusCode != 405 {
		t.Errorf("只能看，得到 %d", res.StatusCode)
	}

	res, body := get(list, "/list/")
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") || res.Header.Get(PageHeader) != "" {
		t.Fatalf("列出檔案，得到 %d %v", res.StatusCode, res.Header)
	}
	order := []string{`href="../"`, `href="./zoo/"`, `href="./100%25%20&amp;%20%231.txt"`, `href="./A.txt"`, `href="./b.txt"`}
	for i, at := 0, 0; i < len(order); i++ {
		next := strings.Index(body[at:], order[i])
		if next < 0 {
			t.Fatalf("少了 %s，或順序不對：%s", order[i], body)
		}
		at += next
	}
	if strings.Contains(body, ".env") || strings.Contains(body, "% & #") {
		t.Errorf("點開頭的不能列，檔名要跳脫：%s", body)
	}
	if _, body := get(list, "/"); !strings.Contains(body, "首頁") || strings.Contains(body, `href="../"`) {
		t.Errorf("有首頁就不列，得到 %s", body)
	}
	if _, body := get(list, "/empty/"); !strings.Contains(body, "沒有檔案") {
		t.Errorf("空的資料夾要說明：%s", body)
	}
}

// 資料夾不見了要說是哪一個。不是這台電腦上的完整位置，一律不打開。
func TestFolderGone(t *testing.T) {
	k := open(t, 443)
	gone := filepath.Join(t.TempDir(), "docs")
	file := filepath.Join(files(t, map[string]string{"a.txt": "a"}), "a.txt")
	for _, folder := range []string{gone, file, "docs", `\\server\share`, "//server/share"} {
		res, body := send(t, "GET", k.data.URL, "docs.localhost", control.ToHeader, control.To{Folder: folder, Browse: true}.String())
		if res.StatusCode != 404 || res.Header.Get(PageHeader) != "nofolder" || !strings.Contains(res.Header.Get(DetailHeader), folder) || !strings.Contains(body, "找不到") {
			t.Errorf("%s 得到 %d %v %q", folder, res.StatusCode, res.Header, body)
		}
	}
	if got := k.g.Folders([]string{gone, file, filepath.Dir(file), `\\server\share`}); len(got) != 1 || got[0] != filepath.Dir(file) {
		t.Errorf("還在的是 %v", got)
	}
}

// 捷徑指到外面的不能跟過去，不然網址可以看到整台電腦的檔案。
func TestFolderLink(t *testing.T) {
	outside := files(t, map[string]string{"secret.txt": "不能看"})
	root := files(t, map[string]string{"real/a.txt": "a"})
	for link, target := range map[string]string{"out": outside, "in": "real"} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Skipf("這台電腦不能建捷徑（%s）：%v", runtime.GOOS, err)
		}
	}
	k := open(t, 443)
	to := control.To{Folder: root, Browse: true}.String()
	if res, body := send(t, "GET", k.data.URL+"/out/secret.txt", "docs.localhost", control.ToHeader, to); res.StatusCode != 404 || strings.Contains(body, "不能看") {
		t.Errorf("指到外面，得到 %d %q", res.StatusCode, body)
	}
	if _, body := send(t, "GET", k.data.URL+"/in/a.txt", "docs.localhost", control.ToHeader, to); body != "a" {
		t.Errorf("指到裡面的照樣能看，得到 %q", body)
	}
}

func TestTitle(t *testing.T) {
	for _, c := range [][3]string{{filepath.FromSlash("/work/docs"), ".", "docs"}, {filepath.FromSlash("/work/docs"), "guide/a.txt", "docs/guide/a.txt"}, {"/", "etc", "/etc"}} {
		if got := titleOf(c[0], c[1]); got != c[2] {
			t.Errorf("%v 得到 %q", c, got)
		}
	}
	if runtime.GOOS == "windows" {
		if got := titleOf(`C:\`, "work"); got != "C:/work" {
			t.Errorf("整個磁碟機得到 %q", got)
		}
	}
}

func TestFolderLanguage(t *testing.T) {
	k := open(t, 443)
	root := files(t, map[string]string{"a.txt": "a", "空的/": ""})
	list := func(path string) string {
		t.Helper()
		_, body := send(t, "GET", k.data.URL+path, "docs.localhost", control.ToHeader, control.To{Folder: root, Browse: true}.String())
		return body
	}
	for code, wants := range map[lang.Code][]string{
		"":   {`lang="zh-Hant-TW"`, "修改時間"},
		"en": {`lang="en"`, "Modified"},
		"ar": {`dir="rtl"`, "وقت التعديل"},
	} {
		k.g.Speaks = func(*http.Request) lang.Code { return code }
		body := list("/")
		for _, want := range wants {
			if !strings.Contains(body, want) {
				t.Errorf("%q 少了 %s：%s", code, want, body)
			}
		}
	}
	if body := list("/no.txt"); !strings.Contains(body, "/no.txt") {
		t.Errorf("得到 %s", body)
	}
}
