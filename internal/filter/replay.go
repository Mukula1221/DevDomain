package filter

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/lang"
)

// Change 是「改一改再送」要改成什麼。
type Change struct {
	Method  string          `json:"method"`
	URI     string          `json:"uri"` // 路徑和參數。網域不能改，不能借 DevDomain 連到別的地方
	Headers []config.Header `json:"headers"`
	Body    *string         `json:"body"` // null 是用原本的
}

var (
	ErrNoRecord  = lang.T("這一筆已經不在了")
	errNotStored = lang.T("現在沒有在記這個網域，送了也看不到結果")
	errSocket    = lang.T("WebSocket 不能再送一次")
	errRunning   = lang.T("這一筆還沒結束")
	errCut       = lang.T("請求的內容太大，沒有全部記下來")
)

// Replay 把記下的請求再送一次，回傳新的一筆的編號。change 是 nil 就照原樣。
//
// 記下的是外層處理過的，所以直接從這裡往下送，不再經過外層。不然標頭和網址會被改兩次。
func (f *Filter) Replay(id string, change *Change) (string, error) {
	old, ok := f.records.copy(id)
	if !ok {
		return "", ErrNoRecord
	}
	now := f.look()
	until := now.watching[old.of].Until
	switch {
	case old.asked.Get("Upgrade") != "":
		return "", errSocket
	case old.ended.IsZero():
		return "", errRunning
	case !until.After(time.Now()):
		return "", errNotStored
	case old.request.size > int64(len(old.request.data)) && (change == nil || change.Body == nil):
		return "", errCut
	}
	r, body, err := again(old, change)
	if err != nil {
		return "", err
	}
	site, _ := strings.CutPrefix(old.of, engine.SiteKey(""))
	before, _ := f.Content(id, Reply)
	t := &trip{settings: now, site: now.siteFor(site, r), asked: true}
	next := newID()
	t.rec = f.records.begin(&record{
		id: next, of: old.of, proto: old.proto, started: time.Now(), method: r.Method, host: old.host, uri: r.RequestURI, tls: old.tls, ip: old.ip, asked: withHost(r),
		replay: &Origin{UUID: id, Edited: change != nil, Status: old.status, Millis: millis(old.ended.Sub(old.started)), Size: old.response.size, sum: sha256.Sum256(before.Data)},
	})
	f.records.add(t.rec, ask, body) // 本來就有完整內容，不用等伺服器來讀
	go func() {
		// 持續推送的回應不會自己結束，最久到不再記的時候
		ctx, cancel := context.WithDeadline(context.WithValue(context.Background(), http.ServerContextKey, f.server), until)
		defer cancel()
		defer func() {
			p := recover()
			crashed := p != nil && p != http.ErrAbortHandler // 送到一半斷掉的是 ErrAbortHandler，前面已經記好了
			if crashed {                                     // 沒有 http.Server 幫忙接住，不接的話管理程式會整個停掉
				log.Printf("%s: %v\n%s", next, p, debug.Stack())
			}
			got, _ := f.Content(next, Reply)
			f.records.update(t.rec, func(x *record) {
				if crashed {
					x.broken = Broken
				}
				if x.ended.IsZero() {
					x.ended = time.Now()
				}
				same := p == nil && sha256.Sum256(got.Data) == x.replay.sum && got.Cut == before.Cut
				x.replay.Same = &same
			})
		}()
		r.Body = io.NopCloser(bytes.NewReader(body))
		if len(body) == 0 {
			r.Body = http.NoBody
		}
		f.run(&nowhere{header: http.Header{}}, r.WithContext(ctx), t)
	}()
	return next, nil
}

// again 照記下的做出一樣的請求。
func again(old record, change *Change) (*http.Request, []byte, error) {
	method, uri, headers, body := old.method, old.uri, endToEnd(old.asked), old.request.data
	if change != nil {
		method, uri = strings.ToUpper(strings.TrimSpace(change.Method)), strings.TrimSpace(change.URI)
		if change.Body != nil {
			body = []byte(*change.Body)
		}
		wanted := http.Header{}
		for _, h := range change.Headers {
			if !config.ValidHeader(h.Name) {
				return nil, nil, lang.T("標頭名稱「{name}」不能用，要像 X-Debug 這樣", h.Name)
			}
			if strings.ContainsAny(h.Value, "\r\n") {
				return nil, nil, lang.T("標頭內容不能換行")
			}
			wanted.Add(h.Name, h.Value)
		}
		if headers = endToEnd(wanted); !config.ValidMethod(method) {
			return nil, nil, lang.T("方法「{name}」不能用，要像 GET 這樣", method)
		}
	}
	for _, name := range forwarded { // 外層加的不讓改，伺服器才知道網域和 https
		if v, ok := old.asked[name]; ok {
			headers[name] = v
		} else {
			delete(headers, name)
		}
	}
	delete(headers, "Host") // Go 把 Host 另外放
	u, err := url.ParseRequestURI(uri)
	if err != nil || !strings.HasPrefix(uri, "/") {
		return nil, nil, lang.T("路徑「{path}」不能用，要像 /api 這樣", uri)
	}
	return &http.Request{Method: method, URL: u, RequestURI: uri, Host: old.host, Header: headers, ContentLength: int64(len(body)), Proto: "HTTP/2.0", ProtoMajor: 2}, body, nil
}

// nowhere 收下重送的回應。內容已經記下來了，不用再留一份。
type nowhere struct{ header http.Header }

func (n *nowhere) Header() http.Header         { return n.header }
func (n *nowhere) WriteHeader(int)             {}
func (n *nowhere) Write(p []byte) (int, error) { return len(p), nil }
func (n *nowhere) Flush()                      {}

// newID 跟 Caddy 給的編號同一種寫法。
func newID() string {
	var b [16]byte
	rand.Read(b[:]) // 不會失敗
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// copy 是某一筆現在的樣子。
func (s *records) copy(id string) (record, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.find(id)
	if r == nil {
		return record{}, false
	}
	return *r, true
}
