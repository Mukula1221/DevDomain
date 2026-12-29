package gate

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"devdomain/lang"
)

// ConnectPath 是加進頁面的程式。頁面打到 localhost:5000 的請求，會改送到對應的網域。
const ConnectPath = "/.devdomain/connect.js"

const connectTag = `<script src="` + ConnectPath + `"></script>`

var (
	//go:embed connect.js
	connectScript string
	//go:embed report.js
	reportScript string
	//go:embed badge.js
	badgeScript string
)

// serveConnect 送出加進頁面的程式。host 是頁面的網域。
func (g *Gate) serveConnect(w http.ResponseWriter, r *http.Request, host string) {
	rewrites := g.registry.Rewrites(host)
	if _, port, ok := strings.Cut(host, ":"); ok { // https 不是開在 443 時，網址要帶 port
		for from, to := range rewrites {
			rewrites[from] = to + ":" + port
		}
	}
	WriteConnect(w, rewrites, false)
	at := g.registry.PageOf(host)
	x := g.registry.Extras(at)
	if x.Console {
		io.WriteString(w, strings.Replace(reportScript, "__PATH__", ConsolePath, 1))
	}
	if x.Branch != "" {
		text := func(s string) string { b, _ := json.Marshal(s); return string(b) } // 一般的文字不會失敗
		io.WriteString(w, strings.NewReplacer("__COLOR__", colorOf(at.Copy), "__BRANCH__", text(x.Branch), "__HIDE__", text(g.say(r, lang.T("點一下藏起來")))).Replace(badgeScript))
	}
}

// WriteConnect 寫出改送請求的程式。table 是頁面裡寫的主機要換成哪一個，phone 是用手機看的時候。
func WriteConnect(w http.ResponseWriter, table map[string]string, phone bool) {
	list, _ := json.Marshal(table) // 文字對文字的表不會失敗
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	strings.NewReplacer("__TABLE__", string(list), "__PHONE__", strconv.FormatBool(phone)).WriteString(w, connectScript)
}

// colorOf 每個分支固定一種顏色，主資料夾是灰的。白字放在上面都看得清楚。
func colorOf(copy string) string {
	if copy == "" {
		return "#3d4457"
	}
	sum := fnv.New32a()
	sum.Write([]byte(copy))
	return fmt.Sprintf("oklch(0.45 0.13 %d)", sum.Sum32()%360)
}

// isPage 是不是瀏覽器在打開網頁，不是頁面裡的程式在抓資料。還沒打開、先載入起來等的不算，打字打到一半就會有。
func isPage(r *http.Request) bool {
	return r.Method == http.MethodGet && slices.Contains([]string{"document", "iframe", "frame"}, r.Header.Get("Sec-Fetch-Dest")) && r.Header.Get("Sec-Purpose") == ""
}

// Inject 在網頁的 <head> 最前面加上 tag。不是網頁，或壓縮過的，就不動。
func Inject(res *http.Response, tag string) {
	h := res.Header
	if !strings.HasPrefix(strings.ToLower(h.Get("Content-Type")), "text/html") || h.Get("Content-Encoding") != "" || res.Body == http.NoBody {
		return
	}
	h.Del("Content-Length")
	res.ContentLength = -1
	res.Body = &injector{ReadCloser: res.Body, tag: tag}
}

var (
	headTag  = regexp.MustCompile(`(?i)<head(\s[^>]*)?>`)
	doctype  = regexp.MustCompile(`(?i)^\s*<!doctype[^>]*>`)
	otherTag = regexp.MustCompile(`(?i)<([a-z][a-z0-9-]*)[\s/>]`)
)

const lookFor = 64 << 10

// injector 邊讀邊找 <head>，找到就馬上往下送，分段送出的頁面才不會卡住。
type injector struct {
	io.ReadCloser
	tag  string
	buf  []byte
	err  error
	done bool
}

func (i *injector) Read(p []byte) (int, error) {
	for !i.done {
		chunk := make([]byte, 4<<10)
		n, err := i.ReadCloser.Read(chunk)
		i.buf, i.err = append(i.buf, chunk[:n]...), err
		if at, ok := place(i.buf, err != nil || len(i.buf) > lookFor); ok {
			i.buf, i.done = slices.Insert(i.buf, at, []byte(i.tag)...), true
		}
	}
	if len(i.buf) > 0 {
		n := copy(p, i.buf)
		i.buf = i.buf[n:]
		return n, nil
	}
	if i.err != nil {
		return 0, i.err
	}
	return i.ReadCloser.Read(p)
}

// place 找出要加在哪裡。沒有 <head> 的頁面加在最前面，但是要在 doctype 後面，不然版面會跑掉。
func place(b []byte, last bool) (at int, ok bool) {
	head := headTag.FindIndex(b)
	for _, m := range otherTag.FindAllSubmatchIndex(b, -1) {
		if head != nil && head[0] <= m[0] {
			break
		}
		if name := bytes.ToLower(b[m[2]:m[3]]); string(name) != "html" && string(name) != "head" {
			head, last = nil, true // 已經有內容了，後面不會再有 <head>
			break
		}
	}
	if head != nil {
		return head[1], true
	}
	if m := doctype.FindIndex(b); m != nil {
		at = m[1]
	}
	return at, last
}
