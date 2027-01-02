package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/filter"
	"devdomain/internal/reply"
	"devdomain/internal/testkit"
)

// browse 帶著 cookie 送一個請求，回傳收到的內容。
func (c *client) browse(method, host, path, body string) string {
	c.t.Helper()
	return c.through(method, host, path, body, "Cookie", "sid=secret")
}

type listed struct {
	Entries []filter.Summary
	Next    string
}

// captured 等到記下這麼多筆，而且都結束了。
func (c *client) captured(n int) []filter.Summary {
	c.t.Helper()
	var got listed
	for range 300 {
		c.want(c.send("GET", "/api/captures", nil), 200, &got)
		ended := 0
		for _, x := range got.Entries {
			if !x.Ended.IsZero() {
				ended++
			}
		}
		if ended == n && len(got.Entries) == n {
			return got.Entries
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.t.Fatalf("要 %d 筆，得到 %+v", n, got.Entries)
	return nil
}

func plainSite(domain, body string) config.Site {
	s := site(domain)
	s.Options.HTTPS, s.Body, s.ContentType = config.HTTPSOff, body, "application/json"
	return s
}

func TestCaptures(t *testing.T) {
	c := open(t, nil)
	ids := c.add(plainSite("shop", `{"ok":true}`), plainSite("blog", "x"))
	of := "site:" + ids[0]
	c.want(c.send("POST", "/api/captures/watch", map[string]any{"of": []string{of}, "on": true}), 200, nil)
	var st stateBody
	c.want(c.send("GET", "/api/state", nil), 200, &st)
	if left := time.Until(st.Watching[of].Until); left < 59*time.Minute || left > time.Hour {
		t.Errorf("要說還剩多久，得到 %v", st.Watching)
	}
	if list, _ := c.s.Engine.Store.History(); len(list) != 3 {
		t.Errorf("是暫時的，不能寫進變更紀錄：%+v", list)
	}

	if got := c.browse("POST", "shop.localhost", "/api/cart?a=1", "apple"); got != `{"ok":true}` {
		t.Errorf("得到 %q", got)
	}
	c.browse("GET", "blog.localhost", "/", "")
	one := c.captured(1)[0]
	if one.URI != "/api/cart?a=1" || one.Method != "POST" || one.Status != 200 || one.Of != of || one.Type != "application/json" {
		t.Errorf("得到 %+v", one)
	}
	var first, same listed
	c.want(c.send("GET", "/api/captures", nil), 200, &first)
	c.want(c.send("GET", "/api/captures?after="+first.Next, nil), 200, &same)
	if same.Entries != nil || same.Next != first.Next {
		t.Errorf("沒有變就不用再送一次：%+v", same)
	}

	var d filter.Detail
	c.want(c.send("GET", "/api/captures/"+one.UUID, nil), 200, &d)
	secret := false
	for _, h := range d.RequestHeaders {
		secret = secret || (h.Name == "Cookie" && h.Secret && h.Value == "sid=secret")
	}
	if !secret || d.Request.Size != 5 || d.Response.Size != 11 {
		t.Errorf("得到 %+v", d)
	}
	for part, want := range map[string]string{"request": "apple", "response": `{"ok":true}`} {
		w := c.send("GET", "/api/captures/"+one.UUID+"/"+part, nil)
		if w.Code != 200 || w.Body.String() != want {
			t.Errorf("%s 得到 %d %q", part, w.Code, w.Body)
		}
		// 記下的網頁在管理畫面的網址打開，不能執行裡面的程式
		h := w.Header()
		if h.Get("Content-Type") != "application/octet-stream" || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") || h.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") || h.Get("Cache-Control") != "no-store" {
			t.Errorf("%s 的標頭不對：%v", part, h)
		}
	}

	var made struct{ UUID string }
	c.want(c.send("POST", "/api/captures/"+one.UUID+"/replay", map[string]any{"change": map[string]any{"method": "PUT", "uri": "/again", "headers": []any{}, "body": "pear"}}), 200, &made)
	again := c.captured(2)[0]
	if again.UUID != made.UUID || again.Method != "PUT" || again.URI != "/again" || !again.Replay {
		t.Errorf("得到 %+v", again)
	}
	c.want(c.send("POST", "/api/captures/"+one.UUID+"/replay", nil), 400, nil)
	c.want(c.send("POST", "/api/captures/"+one.UUID+"/replay", map[string]any{}), 200, nil)
	c.captured(3)

	// 匯出是同一個按鈕：有記下內容的帶完整內容，沒有的照連線記錄寫，重送的也在裡面
	har := c.send("GET", "/api/logs/export?format=har", nil)
	if name := har.Header().Get("Content-Disposition"); !strings.HasSuffix(name, `.har"`) || strings.Contains(har.Body.String(), "sid=secret") || strings.Count(har.Body.String(), `"startedDateTime"`) != 4 {
		t.Errorf("得到 %v %s", har.Header(), har.Body)
	}
	if full := c.send("GET", "/api/logs/export?format=har&raw=1&host=shop.localhost", nil).Body.String(); strings.Count(full, "sid=secret") != 2 || strings.Count(full, `"startedDateTime"`) != 3 || !strings.Contains(full, `"text":"apple"`) || !strings.Contains(full, `"text":"pear"`) {
		t.Errorf("得到 %s", full)
	}

	c.want(c.send("POST", "/api/captures/clear", map[string]any{"of": []string{"site:none"}}), 200, nil)
	c.captured(3)
	c.want(c.send("POST", "/api/captures/clear", map[string]any{"of": []string{of}}), 200, nil)
	c.captured(0)
	c.browse("GET", "shop.localhost", "/once-more", "")
	c.captured(1)
	c.want(c.send("DELETE", "/api/logs", nil), 200, nil) // 同一張表，清掉連線時一起清
	c.captured(0)
	c.want(c.send("GET", "/api/captures/"+one.UUID, nil), 404, nil)
	c.want(c.send("GET", "/api/captures/"+one.UUID+"/response", nil), 404, nil)
	c.want(c.send("POST", "/api/captures/"+one.UUID+"/replay", map[string]any{}), 404, nil)

	c.want(c.send("POST", "/api/captures/watch", map[string]any{"of": []string{of}, "on": false}), 200, nil)
	c.browse("GET", "shop.localhost", "/off", "")
	c.captured(0)
	st = stateBody{}
	if c.want(c.send("GET", "/api/state", nil), 200, &st); len(st.Watching) != 0 {
		t.Errorf("得到 %v", st.Watching)
	}

	var e reply.Error
	c.want(c.send("POST", "/api/captures/watch", map[string]any{"of": []string{"site:gone"}, "on": true}), 404, &e)
	c.want(c.send("POST", "/api/captures/watch", map[string]any{"of": []string{"strange"}, "on": true}), 404, nil)
	for _, path := range []string{"/api/captures/watch", "/api/captures/clear"} {
		if w := c.send("POST", path, map[string]any{"of": []string{of}, "on": true}, "Sec-Fetch-Site", "cross-site", "Origin", "https://evil.test"); w.Code != 403 {
			t.Errorf("別的網站不能打開記錄：%d", w.Code)
		}
	}
}

func TestCaptureImages(t *testing.T) {
	c := open(t, nil)
	for i, kind := range []string{"image/png", "image/svg+xml", "text/html; charset=utf-8", "image/evil"} {
		s := plainSite(fmt.Sprintf("s%d", i), "<svg/>")
		s.ContentType = kind
		id := c.add(s)[0]
		c.want(c.send("POST", "/api/captures/watch", map[string]any{"of": []string{"site:" + id}, "on": true}), 200, nil)
		c.browse("GET", s.Domains[0]+".localhost", "/pictures/logo.x", "")
		one := c.captured(1)[0]
		h := c.send("GET", "/api/captures/"+one.UUID+"/response", nil).Header()
		if picture := i < 2; picture != (h.Get("Content-Type") == kind) || picture == strings.HasPrefix(h.Get("Content-Disposition"), "attachment") || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
			t.Errorf("%s 得到 %v", kind, h)
		}
		if h := c.send("GET", "/api/captures/"+one.UUID+"/response?download", nil).Header(); h.Get("Content-Disposition") != `attachment; filename=logo.x` {
			t.Errorf("下載得到 %v", h)
		}
		c.want(c.send("POST", "/api/captures/clear", map[string]any{}), 200, nil)
	}
}

// 在專案的「連線」打開，每個分支的網址都要記。
func TestWatchWithoutTimeLimit(t *testing.T) {
	c := open(t, nil)
	id := c.add(plainSite("shop", "hello"))[0]
	settings := config.DefaultSettings()
	settings.InspectFor = ""
	c.want(c.send("PUT", "/api/settings", settings), 200, nil)
	c.want(c.send("POST", "/api/captures/watch", map[string]any{"of": []string{"site:" + id}, "on": true}), 200, nil)
	var state struct {
		Watching map[string]struct{ Since, Until time.Time }
	}
	c.want(c.send("GET", "/api/state", nil), 200, &state)
	x, on := state.Watching["site:"+id]
	if !on || !x.Until.IsZero() || time.Since(x.Since) > time.Minute {
		t.Errorf("得到 %+v", state.Watching)
	}
	c.browse("GET", "shop.localhost", "/", "")
	c.captured(1)
}

func TestWatchProject(t *testing.T) {
	c, _ := openAssistant(t)
	c.want(c.send("POST", "/api/captures/watch", map[string]any{"of": []string{"project:p1"}, "on": true}), 200, nil)
	if x := c.s.Engine.Watching()["project:p1"]; strings.Join(x.Hosts, " ") != "shop.localhost api.shop.localhost shop-main.localhost api.shop-main.localhost shop-fix-cart.localhost api.shop-fix-cart.localhost" {
		t.Errorf("得到 %v", x.Hosts)
	}
	if text := testkit.Caddyfile(t, c.s.Engine); !strings.Contains(text, "@dd_watched host shop.localhost") {
		t.Errorf("得到 %s", text)
	}
	c.want(c.send("POST", "/api/captures/watch", map[string]any{"of": []string{"project:nope"}, "on": true}), 404, nil)
	c.s.Engine.HostPort = 1
	c.want(c.send("POST", "/api/captures/watch", map[string]any{"of": []string{"project:p1"}, "on": true}), 503, nil)
	c.want(c.send("POST", "/api/captures/watch", map[string]any{"of": []string{"project:p1"}, "on": false}), 200, nil) // 關掉不用問
}

func TestCacheUsage(t *testing.T) {
	c := open(t, nil)
	s := plainSite("shop", "hello")
	s.Options.Cache = true
	id := c.add(s)[0]
	c.browse("GET", "shop.localhost", "/", "") // 有 cookie，不存
	c.through("GET", "shop.localhost", "/", "")
	var got struct{ Entries, Bytes int }
	for range 100 {
		c.want(c.send("GET", "/api/sites/"+id+"/cache", nil), 200, &got)
		if got.Entries > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got.Entries != 1 || got.Bytes < 5 {
		t.Errorf("得到 %+v", got)
	}
	c.want(c.send("DELETE", "/api/sites/"+id+"/cache", nil), 200, nil)
	c.want(c.send("GET", "/api/sites/"+id+"/cache", nil), 200, &got)
	if got.Entries != 0 {
		t.Errorf("得到 %+v", got)
	}
}

// 假回應的錯誤要對得到是哪一格。
func TestMockProblems(t *testing.T) {
	c := open(t, nil)
	s := plainSite("shop", "")
	s.Options.Mocks = []config.Mock{{Path: "/ok"}, {Path: "/a", Status: 42}}
	var e reply.Error
	w := c.send("POST", "/api/sites", map[string]any{"site": s})
	c.want(w, 422, &e)
	if len(e.Problems) != 1 || e.Problems[0].Field != "options.mocks[1].status" {
		b, _ := json.Marshal(e)
		t.Errorf("得到 %s", b)
	}
}
