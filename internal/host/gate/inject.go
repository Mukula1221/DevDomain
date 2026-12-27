package gate

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// ConnectPath 是加進頁面的程式。頁面打到 localhost:5000 的請求，會改送到對應的網域。
const ConnectPath = "/.devdomain/connect.js"

const connectTag = `<script src="` + ConnectPath + `"></script>`

//go:embed connect.js
var connectScript string

// serveConnect 送出加進頁面的程式。host 是頁面的網域。
func (g *Gate) serveConnect(w http.ResponseWriter, host string) {
	rewrites := g.registry.Rewrites(host)
	if _, port, ok := strings.Cut(host, ":"); ok { // https 不是開在 443 時，網址要帶 port
		for from, to := range rewrites {
			rewrites[from] = to + ":" + port
		}
	}
	table, err := json.Marshal(rewrites)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	io.WriteString(w, strings.Replace(connectScript, "__TABLE__", string(table), 1))
}

// isPage 是不是瀏覽器在打開網頁，不是頁面裡的程式在抓資料。
func isPage(r *http.Request) bool {
	return r.Method == http.MethodGet && slices.Contains([]string{"document", "iframe", "frame"}, r.Header.Get("Sec-Fetch-Dest"))
}

func inject(res *http.Response) {
	h := res.Header
	if !strings.HasPrefix(strings.ToLower(h.Get("Content-Type")), "text/html") || h.Get("Content-Encoding") != "" || res.Body == http.NoBody {
		return
	}
	h.Del("Content-Length")
	res.ContentLength = -1
	res.Body = &injector{ReadCloser: res.Body}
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
			i.buf, i.done = slices.Insert(i.buf, at, []byte(connectTag)...), true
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
