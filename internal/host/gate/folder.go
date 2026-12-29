package gate

import (
	"cmp"
	_ "embed"
	"fmt"
	"html/template"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/lang"
)

const (
	indexFile = "index.html"
	// folderWait 是看資料夾在不在最多等多久。網路磁碟斷線時會卡住幾十秒。
	folderWait = time.Second
)

//go:embed folder.html
var folderPage string

var folderTemplate = template.Must(template.New("folder").Parse(folderPage))

// Windows 會照登錄檔決定檔案的類型，有些電腦的 .js 會變成純文字，瀏覽器就不執行。常用的固定下來。
func init() {
	for ext, kind := range map[string]string{
		".html": "text/html; charset=utf-8", ".htm": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8",
		".json": "application/json", ".map": "application/json", ".webmanifest": "application/manifest+json", ".wasm": "application/wasm", ".xml": "text/xml; charset=utf-8", ".txt": "text/plain; charset=utf-8", ".md": "text/plain; charset=utf-8",
		".svg": "image/svg+xml", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp", ".avif": "image/avif", ".ico": "image/x-icon",
		".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf", ".mp4": "video/mp4", ".webm": "video/webm", ".mp3": "audio/mpeg", ".pdf": "application/pdf",
	} {
		if err := mime.AddExtensionType(ext, kind); err != nil {
			panic(err) // 上面的表寫錯了
		}
	}
}

// openFolder 打開電腦上的資料夾。之後只看得到裡面的，用 .. 或捷徑都出不去。
func openFolder(folder string) (*os.Root, error) {
	if !registry.OnThisComputer(folder) {
		return nil, fs.ErrNotExist
	}
	return os.OpenRoot(folder)
}

// Folders 回答這幾個資料夾有哪些還在。
func (g *Gate) Folders(list []string) []string {
	type answer struct {
		folder string
		ok     bool
	}
	answers := make(chan answer, len(list))
	for _, folder := range list {
		go func() {
			root, err := openFolder(folder)
			if err == nil {
				root.Close()
			}
			answers <- answer{folder, err == nil}
		}()
	}
	out, late := []string{}, time.After(folderWait)
	for range list {
		select {
		case a := <-answers:
			if a.ok {
				out = append(out, a.folder)
			}
		case <-late:
			return out
		}
	}
	return out
}

var shortName = regexp.MustCompile(`~\d`)

// hidden 是不給看的：點開頭的通常是密碼和 git 的記錄。
func hidden(root *os.Root, name string) bool {
	if name == "." {
		return false
	}
	at := "."
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") {
			return true
		}
		if filepath.Separator == '\\' {
			// Windows 的 .git 也叫 GIT~1，看起來像短檔名的，要跟真的名稱一樣才算數
			if strings.Contains(part, `\`) || (shortName.MatchString(part) && !slices.ContainsFunc(names(root, at), func(real string) bool { return strings.EqualFold(real, part) })) {
				return true
			}
		}
		at = path.Join(at, part)
	}
	return false
}

func names(root *os.Root, name string) []string {
	d, err := root.Open(filepath.FromSlash(name))
	if err != nil {
		return nil
	}
	defer d.Close()
	list, _ := d.Readdirnames(-1) // 讀到一半出錯時，當成後面的不存在
	return list
}

// find 找資料夾裡的一個檔案或資料夾。沒有、不給看、不是一般檔案的都算找不到。
func find(root *os.Root, name string) (fs.FileInfo, error) {
	if hidden(root, name) {
		return nil, fs.ErrNotExist
	}
	info, err := root.Stat(filepath.FromSlash(name))
	if err == nil && !info.IsDir() && !info.Mode().IsRegular() {
		return nil, fs.ErrNotExist
	}
	return info, err
}

// serveFolder 給電腦上某個資料夾裡的檔案，規則跟 Caddy 的 file_server 一樣。
func (g *Gate) serveFolder(w http.ResponseWriter, r *http.Request, to control.To) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "DevDomain: "+g.say(r, lang.T("資料夾裡的檔案只能看")), http.StatusMethodNotAllowed)
		return
	}
	root, err := openFolder(to.Folder)
	if err != nil {
		g.lost(w, r, "nofolder", lang.T("找不到{path}", to.Folder))
		return
	}
	defer root.Close()

	name := cmp.Or(strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/"), ".")
	slash := strings.HasSuffix(r.URL.Path, "/")
	title := titleOf(to.Folder, name)
	if to.PHP {
		g.servePHP(w, r, root, name, slash, to.Folder)
		return
	}
	why := lang.T("{path}不存在", title)
	index := path.Join(name, indexFile)
	if info, err := find(root, name); err == nil {
		inside, err := find(root, index)
		hasIndex := err == nil && !inside.IsDir()
		switch {
		case !info.IsDir() && slash:
			move(w, r, "../"+path.Base(name))
			return
		case !info.IsDir():
			g.serveFile(w, r, root, name)
			return
		case !slash && (hasIndex || to.Browse): // 結尾沒有 / 的話，頁面裡的相對位置會少一層
			move(w, r, path.Base(name)+"/")
			return
		case hasIndex:
			g.serveFile(w, r, root, index)
			return
		case to.Browse && !to.SPA:
			g.list(w, r, root, name, title)
			return
		}
		why = lang.T("{path}裡面沒有{file}", title, indexFile)
	}
	if to.SPA {
		if info, err := find(root, indexFile); err == nil && !info.IsDir() {
			g.serveFile(w, r, root, indexFile)
			return
		}
	}
	g.lost(w, r, "nofile", why)
}

const indexPHP = "index.php"

// servePHP 給 PHP 網站裡的圖片、CSS 這些檔案。要由 PHP 回答的，說是哪一支，由 Caddy 交給 PHP-FPM。
func (g *Gate) servePHP(w http.ResponseWriter, r *http.Request, root *os.Root, name string, slash bool, folder string) {
	isFile := func(name string) bool {
		info, err := find(root, name)
		return err == nil && !info.IsDir()
	}
	run := func(name string) {
		w.Header().Set(control.RunHeader, (&url.URL{Path: "/" + name}).EscapedPath())
		w.WriteHeader(http.StatusNoContent)
	}
	info, err := find(root, name)
	switch {
	case strings.Contains(strings.ToLower(name), ".php"):
		// 平常的 Caddy 已經直接交給 PHP 了。走到這裡的是「index.php.」這種 Windows 也打得開的寫法，不能把程式碼送出去
	case err != nil:
	case !info.IsDir() && !slash:
		g.serveFile(w, r, root, name)
		return
	case info.IsDir():
		for _, index := range []string{indexPHP, indexFile} {
			inside := path.Join(name, index)
			if !isFile(inside) {
				continue
			}
			switch {
			case !slash: // 頁面裡的相對位置才不會少一層
				move(w, r, path.Base(name)+"/")
			case index == indexPHP:
				run(inside)
			default:
				g.serveFile(w, r, root, inside)
			}
			return
		}
	}
	if !isFile(indexPHP) {
		g.lost(w, r, "nofile", lang.T("{path}裡面沒有{file}", titleOf(folder, "."), indexPHP))
		return
	}
	run(indexPHP) // 其他的網址都由最上層的 index.php 決定，Laravel、WordPress 都是這樣
}

// titleOf 是標題和說明裡的寫法，從選的那個資料夾開始寫。
func titleOf(folder, name string) string {
	base := filepath.Base(folder)
	if base == string(filepath.Separator) { // 整個磁碟機
		base = cmp.Or(filepath.VolumeName(folder), "/")
	}
	return path.Join(base, name)
}

// lost 說明為什麼沒有東西可以看。用瀏覽器打開時，Caddy 會換成提示頁。
func (g *Gate) lost(w http.ResponseWriter, r *http.Request, page string, why *lang.Text) {
	reason := g.say(r, why)
	w.Header().Set(DetailHeader, reason)
	notice(w, page, http.StatusNotFound, reason)
}

// move 換到同一層的另一個位置。用相對位置，網域的路徑規則去掉開頭那一段時也對。
func move(w http.ResponseWriter, r *http.Request, to string) {
	to = (&url.URL{Path: to}).EscapedPath() // 檔名可能有 : 和中文
	if r.URL.RawQuery != "" {
		to += "?" + r.URL.RawQuery
	}
	w.Header().Set("Location", to)
	w.WriteHeader(http.StatusTemporaryRedirect) // 永久的瀏覽器會一直記著，之後網域改接別的地方就打不開
}

func (g *Gate) serveFile(w http.ResponseWriter, r *http.Request, root *os.Root, name string) {
	f, err := root.Open(filepath.FromSlash(name))
	if err != nil {
		g.lost(w, r, "nofile", lang.T("{file}打不開，可能沒有權限", path.Base(name)))
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		g.lost(w, r, "nofile", lang.T("{file}打不開", path.Base(name)))
		return
	}
	w.Header().Set("Cache-Control", "no-cache") // 每次都要問有沒有改過，存檔之後重新整理才看得到
	if kind := mime.TypeByExtension(strings.ToLower(path.Ext(name))); kind != "" {
		w.Header().Set("Content-Type", kind)
	}
	http.ServeContent(w, r, "", info.ModTime(), f)
}

// listed 是清單上的一個檔案或資料夾。
type listed struct {
	Name, Link, Size, Time string
	dir                    bool
}

// list 列出資料夾裡有什麼，資料夾排前面。
func (g *Gate) list(w http.ResponseWriter, r *http.Request, root *os.Root, name, title string) {
	var all []listed
	for _, one := range names(root, name) {
		info, err := find(root, path.Join(name, one)) // 指到外面的捷徑打不開，不用列
		if err != nil {
			continue
		}
		x := listed{Name: one, Link: "./" + url.PathEscape(one), Size: sizeOf(info.Size()), Time: info.ModTime().Format("2006-01-02 15:04"), dir: info.IsDir()}
		if x.dir {
			x.Name, x.Link, x.Size = x.Name+"/", x.Link+"/", ""
		}
		all = append(all, x)
	}
	slices.SortFunc(all, func(a, b listed) int {
		if a.dir != b.dir {
			if a.dir {
				return -1
			}
			return 1
		}
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	c := lang.Source
	if g.Speaks != nil {
		c = cmp.Or(g.Speaks(r), c)
	}
	texts := map[string]string{}
	for name, text := range map[string]*lang.Text{"up": lang.T("上一層"), "name": lang.T("名稱"), "size": lang.T("大小"), "time": lang.T("修改時間"), "empty": lang.T("這個資料夾裡沒有檔案。")} {
		texts[name] = text.In(c)
	}
	folderTemplate.Execute(w, map[string]any{"Title": title, "Up": name != ".", "All": all, "Lang": lang.Of(c), "Text": texts}) // 瀏覽器斷線才會寫不進去
}

func sizeOf(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	size := float64(n)
	for _, unit := range []string{"KB", "MB", "GB"} {
		if size /= 1024; size < 1024 || unit == "GB" {
			if size < 10 {
				return fmt.Sprintf("%.1f %s", size, unit)
			}
			return fmt.Sprintf("%.0f %s", size, unit)
		}
	}
	return ""
}
