package filter_test

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/filter"
	"devdomain/internal/testkit"
)

// last 是最近記下的一筆，等到它結束。
func (w *world) last(path string) filter.Detail {
	w.t.Helper()
	for range 2000 { // 電腦忙的時候要等比較久
		for _, x := range w.f.List() {
			if x.URI == path && !x.Ended.IsZero() {
				d, _ := w.f.Detail(x.UUID)
				return d
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	w.t.Fatalf("沒有記下 %s，有的是 %+v", path, w.f.List())
	return filter.Detail{}
}

// logged 是連線記錄裡的那一筆。Caddy 送完回應才寫。
func (w *world) logged(path string) accesslog.Request {
	w.t.Helper()
	for range 1000 {
		all, err := accesslog.Requests(w.e.AccessLog(), w.e.Here(), "", accesslog.Filter{}, 0)
		if err != nil {
			w.t.Fatal(err)
		}
		if i := slices.IndexFunc(all.Entries, func(r accesslog.Request) bool { return r.URI == path }); i >= 0 {
			return all.Entries[i]
		}
		time.Sleep(20 * time.Millisecond)
	}
	w.t.Fatalf("連線記錄沒有 %s", path)
	return accesslog.Request{}
}

func (w *world) body(id string, which filter.Side) string {
	w.t.Helper()
	c, ok := w.f.Content(id, which)
	if !ok {
		w.t.Fatalf("沒有 %s", id)
	}
	return string(c.Data)
}

func value(lines []filter.HeaderLine, name string) string {
	for _, h := range lines {
		if h.Name == name {
			return h.Value
		}
	}
	return ""
}

func TestCaptureHeadersAndContent(t *testing.T) {
	w := open(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Set-Cookie", "sid=abc")
		w.Header().Set("X-Saw-Encoding", r.Header.Get("Accept-Encoding"))
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			w.Header().Set("Content-Encoding", "gzip")
			z := gzip.NewWriter(w)
			defer z.Close()
			fmt.Fprintf(z, `{"got":%q}`, b)
			return
		}
		fmt.Fprintf(w, `{"got":%q}`, b)
	}))
	shop := w.add("shop", nil)
	w.add("blog", nil)
	w.watch(shop)

	res, got := w.send(w.h2, "POST", "shop", "/api/cart?a=1", strings.NewReader("two apples"), "Accept-Encoding", "gzip, deflate, br, zstd", "Cookie", "sid=old", "Content-Type", "text/plain")
	if z, err := gzip.NewReader(bytes.NewReader(got)); err != nil {
		t.Errorf("瀏覽器收到的還是壓縮過的：%v %q", err, got)
	} else if b, _ := io.ReadAll(z); string(b) != `{"got":"two apples"}` {
		t.Errorf("得到 %q", b)
	}
	if saw := res.Header.Get("X-Saw-Encoding"); saw != "gzip" {
		t.Errorf("只能用解得開的壓縮方式，伺服器看到 %q", saw)
	}
	d := w.last("/api/cart?a=1")
	if d.Method != "POST" || d.Status != 200 || d.URL() != w.url("shop", "/api/cart?a=1") || d.Proto != "HTTP/2.0" || d.TLS != "tls1.3" || d.IP != "127.0.0.1" || d.Of != engine.SiteKey(shop.ID) || d.Type != "application/json" || d.Target != w.target || d.Received != 10 {
		t.Errorf("得到 %+v", d.Summary)
	}
	if d.Millis <= 0 || d.Wait <= 0 || d.Wait > d.Millis || d.Broken != "" {
		t.Errorf("時間不對：%v %v %q", d.Wait, d.Millis, d.Broken)
	}
	if w.body(d.UUID, filter.Ask) != "two apples" || w.body(d.UUID, filter.Reply) != `{"got":"two apples"}` {
		t.Errorf("內容得到 %q 和 %q", w.body(d.UUID, filter.Ask), w.body(d.UUID, filter.Reply))
	}
	if d.Request.Size != 10 || d.Response.Size != int64(len(got)) || d.Response.Encoding != "gzip" {
		t.Errorf("得到 %+v %+v", d.Request, d.Response)
	}
	if value(d.RequestHeaders, "Accept-Encoding") != "gzip, deflate, br, zstd" || value(d.RequestHeaders, "Cookie") != "sid=old" || value(d.ResponseHeaders, "Set-Cookie") != "sid=abc" {
		t.Errorf("標頭要照瀏覽器送的：%v %v", d.RequestHeaders, d.ResponseHeaders)
	}
	for _, h := range append(d.RequestHeaders, d.ResponseHeaders...) {
		if h.Secret != slices.Contains([]string{"Cookie", "Set-Cookie"}, h.Name) || strings.HasPrefix(h.Name, "X-Devdomain") || h.Name == "Via" {
			t.Errorf("得到 %+v", h)
		}
	}

	// 跟連線記錄對得起來，每一項寫的也一樣。時間是各自量的
	line, same := w.logged("/api/cart?a=1"), d.Summary.Request
	same.Time, same.Millis, same.Wait = line.Time, line.Millis, line.Wait
	if line != same {
		t.Errorf("連線記錄是\n%+v\n記下的是\n%+v", line, same)
	}

	// 沒有打開的網域、提示頁的檢查，都不記
	w.send(w.h2, "GET", "blog", "/other", nil)
	w.send(w.h2, "GET", "shop", "/check", nil, "X-DevDomain-Check", "1")
	w.watching(func(all engine.Watching) { clear(all) })
	w.send(w.h2, "GET", "shop", "/after", nil)
	if list := w.f.List(); len(list) != 1 {
		t.Errorf("得到 %+v", list)
	}
}

// 記下來不能影響正在送的內容，再大也只留前面。
func TestCaptureBigContent(t *testing.T) {
	w := open(t, http.HandlerFunc(echo))
	settings := config.DefaultSettings()
	settings.InspectBody = "10KB"
	if err := w.e.SaveSettings(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	w.watch(w.add("shop", nil))
	big := strings.Repeat("0123456789abcdef", 200_000)
	_, got := w.send(w.h2, "POST", "shop", "/ok?up", strings.NewReader(big))
	if !strings.Contains(string(got), "3200000 bytes") {
		t.Errorf("上傳得到 %.200s", got)
	}
	_, got = w.send(w.h2, "GET", "shop", "/big?3000000", nil)
	if len(got) != 3_000_000 {
		t.Errorf("下載得到 %d", len(got))
	}
	up, down := w.last("/ok?up"), w.last("/big?3000000")
	if up.Request.Size != 3_200_000 || up.Request.Kept != 10_000 || down.Response.Size != 3_000_000 || down.Response.Kept != 10_000 || w.body(up.UUID, filter.Ask) != big[:10_000] {
		t.Errorf("得到 %+v %+v", up.Request, down.Response)
	}
}

// 還沒結束的也看得到。
func TestCaptureWhileRunning(t *testing.T) {
	more := make(chan string)
	w := open(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/half" {
			w.Header().Set("Content-Length", "100")
			io.WriteString(w, "half")
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for {
			select {
			case text := <-more:
				io.WriteString(w, text)
				w.(http.Flusher).Flush()
			case <-r.Context().Done(): // 不結束的話，測試失敗時會卡在關伺服器
				return
			}
		}
	}))
	w.watch(w.add("shop", nil))
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	go func() { more <- "data: 1\n\n" }()
	req, _ := http.NewRequestWithContext(ctx, "GET", w.url("shop", "/events"), nil)
	res, err := w.h2.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	more <- "data: 2\n\n"
	io.ReadFull(res.Body, make([]byte, 18))
	list := w.f.List()
	if len(list) != 1 || !list[0].Ended.IsZero() || list[0].Status != 200 || w.body(list[0].UUID, filter.Reply) != "data: 1\n\ndata: 2\n\n" {
		t.Errorf("進行中的得到 %+v", list)
	}
	leave()
	if d := w.last("/events"); d.Broken != filter.Gone {
		t.Errorf("瀏覽器自己關掉的要看得出來，得到 %q", d.Broken)
	}
	w.send(w.h2, "GET", "shop", "/half", nil)
	if d := w.last("/half"); d.Broken != filter.Broken || w.body(d.UUID, filter.Reply) != "half" {
		t.Errorf("伺服器中途斷掉的要看得出來，得到 %q", d.Broken)
	}
}

func TestCaptureWebSocket(t *testing.T) {
	asked := make(chan string, 1)
	w := open(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- r.Header.Get("Sec-Websocket-Extensions")
		c, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: x\r\n\r\n")
		rw.WriteString("\x81\x05hello")
		rw.Flush()
		b := make([]byte, 9)
		io.ReadFull(rw, b)
		rw.WriteString("\x88\x02\x03\xe8")
		rw.Flush()
	}))
	w.watch(w.add("shop", nil))
	c, from, up := w.upgrade("/hmr", "Sec-WebSocket-Extensions", "permessage-deflate")
	if up.Header.Get("Sec-Websocket-Accept") != "x" {
		t.Errorf("得到 %+v", up)
	}
	b := make([]byte, 7)
	io.ReadFull(from, b)
	c.Write([]byte{0x81, 0x83, 0, 0, 0, 0, 'h', 'e', 'y'})
	end, _ := io.ReadAll(from)
	if string(b) != "\x81\x05hello" || string(end) != "\x88\x02\x03\xe8" {
		t.Errorf("內容不能變：%q %q", b, end)
	}
	if got := <-asked; got != "" {
		t.Errorf("要請伺服器不要壓縮，不然看不懂，伺服器收到 %q", got)
	}
	d := w.last("/hmr")
	said, _ := w.f.Messages(d.UUID, 0)
	var got []string
	for _, m := range said {
		got = append(got, fmt.Sprintf("%v %s %s", m.Sent, m.Kind, m.Data))
	}
	if d.Status != 101 || d.Messages != 3 || !slices.Equal(got, []string{"false text hello", "true text hey", "false close \x03\xe8"}) {
		t.Errorf("得到 %+v %q", d.Summary, got)
	}
	if value(d.RequestHeaders, "Sec-Websocket-Extensions") == "" {
		t.Error("記下的要照瀏覽器送的")
	}
}

// 專案自動的網域沒有存成設定，也要能記。別的專案不受影響。
func TestCaptureAutoDomain(t *testing.T) {
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, r.Host, r.Header.Get("X-Forwarded-Proto"), r.Header.Get("X-DevDomain-Token"))
	}))
	defer host.Close()
	w := open(t, http.HandlerFunc(echo))
	w.e.HostToken, w.e.HostPort = "secret", testkit.PortOf(t, host.URL)
	w.watching(func(all engine.Watching) {
		all[engine.ProjectKey("p1")] = engine.Watched{Until: time.Now().Add(time.Hour), Hosts: []string{"cart.localhost", "api.cart.localhost"}}
	})
	for _, domain := range []string{"api.cart", "blog"} {
		if _, got := w.send(w.h2, "GET", domain, "/x", nil); string(got) != fmt.Sprintf("%s.localhost:%dhttps", domain, w.e.HTTPSPort) {
			t.Errorf("%s 得到 %q", domain, got)
		}
	}
	if list := w.f.List(); len(list) != 1 || list[0].Of != "project:p1" || !strings.HasPrefix(list[0].Host, "api.cart.localhost") {
		t.Errorf("得到 %+v", list)
	}
}

// 時間到就不再記。檔案還沒更新之前也一樣。
func TestCaptureStopsOnTime(t *testing.T) {
	w := open(t, http.HandlerFunc(echo))
	shop := w.add("shop", nil)
	until := time.Now().Add(4 * time.Second) // 換設定要一點時間，電腦忙的時候更久
	w.watching(func(all engine.Watching) { all[engine.SiteKey(shop.ID)] = engine.Watched{Until: until} })
	w.send(w.h2, "GET", "shop", "/before", nil)
	time.Sleep(time.Until(until) + 50*time.Millisecond)
	w.send(w.h2, "GET", "shop", "/after", nil)
	if list := w.f.List(); len(list) != 1 || list[0].URI != "/before" {
		t.Errorf("得到 %+v", list)
	}
}

// refuse 是不看內容就回答的伺服器，例如還沒登入。
func refuse(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusUnauthorized, ProtoMajor: 2, Header: http.Header{}, Body: http.NoBody, Request: r}, nil
}

// 伺服器不看內容就回答時，也要看得到自己送了什麼。
func TestCaptureContentNobodyRead(t *testing.T) {
	b := newBench(t, nil, nil)
	b.f.Through(roundTrip(refuse))
	content := func(d filter.Detail) string { c, _ := b.f.Content(d.UUID, filter.Ask); return string(c.Data) }
	if a := b.ask("POST /login", `{"user":"demo"}`); a.status != http.StatusUnauthorized {
		t.Fatalf("得到 %+v", a)
	}
	first := b.newest()
	if content(first) != `{"user":"demo"}` || first.Request.Size != 15 || first.Received != 15 {
		t.Errorf("瀏覽器送來的得到 %q %+v", content(first), first.Request)
	}
	// 重送的本來就有完整內容，不用看有沒有人讀
	if again := b.replay(first.UUID, &filter.Change{Method: "PUT", URI: "/again", Body: new("pear")}); content(again) != "pear" || again.Request.Size != 4 {
		t.Errorf("重送的得到 %q %+v", content(again), again.Request)
	}
}

// 內容一直沒有送完時，伺服器已經回答的不能跟著等。收到的那一段要記下來。
func TestAnswerDoesNotWaitForContent(t *testing.T) {
	b := newBench(t, nil, nil)
	b.f.Through(roundTrip(refuse))
	c, err := net.Dial("tcp", strings.TrimPrefix(b.url, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	io.WriteString(c, "POST /slow HTTP/1.1\r\nHost: shop.localhost\r\nX-DevDomain-Site: shop slow HTTP/1.1\r\nContent-Length: 10\r\n\r\nabc")
	began := time.Now()
	res, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("得到 %+v %v", res, err)
	}
	if _, err := io.ReadAll(res.Body); err != nil || time.Since(began) > 2*time.Second {
		t.Errorf("回應等了 %v，%v", time.Since(began), err)
	}
	d := b.record("slow")
	if kept, _ := b.f.Content(d.UUID, filter.Ask); string(kept.Data) != "abc" {
		t.Errorf("記下的是 %q", kept.Data)
	}
	if d.Request.Size != 10 || d.Request.Kept != 3 {
		t.Errorf("要看得出只收到一部分，得到 %+v", d.Request)
	}
}

// 伺服器已經回答了，內容晚一點才讀得到，例如電腦很忙。不能記成空的。
func TestContentArrivesAfterAnswer(t *testing.T) {
	b := newBench(t, nil, nil)
	b.f.Through(roundTrip(refuse))
	c, err := net.Dial("tcp", strings.TrimPrefix(b.url, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	io.WriteString(c, "POST /late HTTP/1.1\r\nHost: shop.localhost\r\nX-DevDomain-Site: shop late HTTP/1.1\r\nContent-Length: 10\r\n\r\n")
	time.Sleep(300 * time.Millisecond)
	io.WriteString(c, "abcdefghij")
	if res, err := http.ReadResponse(bufio.NewReader(c), nil); err != nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("得到 %+v %v", res, err)
	}
	d := b.record("late")
	if kept, _ := b.f.Content(d.UUID, filter.Ask); string(kept.Data) != "abcdefghij" || d.Request.Size != 10 || d.Request.Kept != 10 {
		t.Errorf("記下的是 %q %+v", kept.Data, d.Request)
	}
}

// 伺服器斷掉時，瀏覽器的內容可能還沒送完，也要馬上斷線。
func TestAbortDoesNotWaitForContent(t *testing.T) {
	b := newBench(t, nil, nil)
	b.f.Through(roundTrip(func(*http.Request) (*http.Response, error) { panic(http.ErrAbortHandler) }))
	c, err := net.Dial("tcp", strings.TrimPrefix(b.url, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	io.WriteString(c, "POST /half HTTP/1.1\r\nHost: shop.localhost\r\nX-DevDomain-Site: shop half HTTP/1.1\r\nContent-Length: 10\r\n\r\nabc")
	began := time.Now()
	if got, _ := io.ReadAll(c); len(got) > 0 || time.Since(began) > 3*time.Second {
		t.Errorf("等了 %v 得到 %q", time.Since(began), got)
	}
}
