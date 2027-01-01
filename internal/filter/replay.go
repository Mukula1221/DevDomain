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

// Change 是「編輯後重送」要改成什麼。
type Change struct {
	Method  string          `json:"method"`
	URI     string          `json:"uri"` // 路徑和參數。網域不能改，不能借 DevDomain 連到別的地方
	Headers []config.Header `json:"headers"`
	Body    *string         `json:"body"` // null 是用原本的
}

var (
	ErrNoRecord  = lang.T("這筆記錄已不存在")
	errNotStored = lang.T("目前未記錄這個網域，無法檢視重送的結果")
	errSocket    = lang.T("WebSocket 無法重送")
	errRunning   = lang.T("這筆請求尚未結束")
	errCut       = lang.T("請求內容過大，未完整記錄")
)

// Replay 把記下的請求再送一次，回傳新的一筆的編號。change 是 nil 就照原樣。
//
// 記下的是外層處理過的，所以直接從這裡往下送，不再經過外層。不然標頭和網址會被改兩次。
func (f *Filter) Replay(id string, change *Change) (string, error) {
	old, from, ok := f.records.find(id, time.Time{})
	if !ok {
		return "", ErrNoRecord
	}
	now := f.look()
	watched, on := now.watching[old.Of]
	switch {
	case http.Header(old.Asked).Get("Upgrade") != "":
		return "", errSocket
	case old.Ended.IsZero():
		return "", errRunning
	case !on || watched.Over(time.Now()):
		return "", errNotStored
	case old.Received > old.AskKept && (change == nil || change.Body == nil):
		return "", errCut
	}
	asked, _, err := contentOf(old, from, Ask)
	if err != nil {
		return "", ErrNoRecord
	}
	r, body, err := again(old, asked, change)
	if err != nil {
		return "", err
	}
	site, _ := strings.CutPrefix(old.Of, engine.SiteKey(""))
	before, _ := f.Content(id, Reply)
	t := &trip{settings: now, site: now.siteFor(site, r), asked: true}
	next := newID()
	t.rec = f.records.begin(&record{
		id: next, of: old.Of, proto: old.Proto, started: time.Now(), method: r.Method, host: r.Host, uri: r.RequestURI, tls: old.TLS, ip: old.IP, asked: withHost(r),
		replay: &Origin{UUID: old.UUID, Edited: change != nil, Status: old.Status, Millis: millis(old.Ended.Sub(old.Started)), Size: old.Size, sum: sha256.Sum256(before.Data)},
	})
	f.records.hold(t.rec)           // 比完內容一不一樣，才算寫完
	f.records.add(t.rec, ask, body) // 本來就有完整內容，不用等伺服器來讀
	go func() {
		// 持續推送的回應不會自己結束，最久到不再記的時候
		ctx, cancel := context.WithCancel(context.WithValue(context.Background(), http.ServerContextKey, f.server))
		defer cancel()
		if !watched.Until.IsZero() {
			defer time.AfterFunc(time.Until(watched.Until), cancel).Stop()
		}
		defer func() {
			p := recover()
			crashed := p != nil && p != http.ErrAbortHandler // 送到一半斷掉的是 ErrAbortHandler，前面已經記好了
			if crashed {                                     // 沒有 http.Server 幫忙接住，不接的話管理程式會整個停掉
				log.Printf("%s: %v\n%s", next, p, debug.Stack())
			}
			got, _ := f.Content(next, Reply)
			f.records.release(t.rec, func(x *record) {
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
func again(old saved, body []byte, change *Change) (*http.Request, []byte, error) {
	sent := http.Header(old.Asked)
	method, uri, headers := old.Method, old.URI, endToEnd(sent)
	if change != nil {
		method, uri = strings.ToUpper(strings.TrimSpace(change.Method)), strings.TrimSpace(change.URI)
		if change.Body != nil {
			body = []byte(*change.Body)
		}
		wanted := http.Header{}
		for _, h := range change.Headers {
			if !config.ValidHeader(h.Name) {
				return nil, nil, lang.T("標頭名稱「{name}」格式錯誤，格式例如 X-Debug", h.Name)
			}
			if strings.ContainsAny(h.Value, "\r\n") {
				return nil, nil, lang.T("標頭內容不能換行")
			}
			wanted.Add(h.Name, h.Value)
		}
		if headers = endToEnd(wanted); !config.ValidMethod(method) {
			return nil, nil, lang.T("方法「{name}」格式錯誤，格式例如 GET", method)
		}
	}
	for _, name := range forwarded { // 外層加的不讓改，伺服器才知道網域和 https
		if v, ok := sent[name]; ok {
			headers[name] = v
		} else {
			delete(headers, name)
		}
	}
	delete(headers, "Host") // Go 把 Host 另外放
	u, err := url.ParseRequestURI(uri)
	if err != nil || !strings.HasPrefix(uri, "/") {
		return nil, nil, lang.T("路徑「{path}」格式錯誤，格式例如 /api", uri)
	}
	return &http.Request{Method: method, URL: u, RequestURI: uri, Host: sent.Get("Host"), Header: headers, ContentLength: int64(len(body)), Proto: "HTTP/2.0", ProtoMajor: 2}, body, nil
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
