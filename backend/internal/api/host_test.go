package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/host/control"
	"devdomain/internal/reply"
	"devdomain/internal/testkit"
)

type hostAnswer struct {
	Host struct {
		Enabled, Online bool
		State           struct{ Version string }
	}
}

// settled 等背景的檢查做完，它還在讀引擎的設定，不能這時候改。
func (c *client) settled() {
	c.t.Helper()
	c.until("背景的檢查做完", func() bool {
		c.s.reach.mu.Lock()
		defer c.s.reach.mu.Unlock()
		return !c.s.reach.busy
	})
}

func TestHostProgram(t *testing.T) {
	c := open(t, nil)
	var seen atomic.Value // 同時會有好幾個請求
	seen.Store("")
	var slow atomic.Bool
	program := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-DevDomain-Token") != "secret" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if slow.Load() {
			time.Sleep(time.Second)
		}
		b, _ := io.ReadAll(r.Body)
		seen.Store(r.Method + " " + r.URL.RequestURI() + " " + string(b))
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/.devdomain/host/use" {
			w.WriteHeader(http.StatusConflict)
			io.WriteString(w, `{"code":"failed","message":"fix-cart 未執行"}`)
			return
		}
		io.WriteString(w, `{"version":"9.9.9"}`)
	}))
	defer program.Close()
	u, _ := url.Parse(program.URL)
	c.s.Engine.HostPort, _ = strconv.Atoi(u.Port())

	var view hostAnswer
	c.want(c.send("GET", "/api/state", nil), 200, &view)
	if view.Host.Enabled || view.Host.Online {
		t.Errorf("沒有 token 代表沒有這個功能：%+v", view)
	}
	c.want(c.send("POST", "/api/host/use", map[string]string{}), 404, nil)

	c.settled()
	c.s.Engine.HostToken = "secret"
	slow.Store(true)
	start := time.Now()
	c.want(c.send("GET", "/api/state", nil), 200, &view)
	if view.Host.Online || time.Since(start) > 900*time.Millisecond {
		t.Errorf("還沒連上過的不能讓畫面一直等：%+v，花了 %s", view, time.Since(start))
	}
	slow.Store(false)
	c.want(c.send("GET", "/api/state", nil), 200, &view)
	if !view.Host.Enabled || !view.Host.Online || view.Host.State.Version != "9.9.9" {
		t.Errorf("狀態沒有帶過來：%+v", view)
	}
	slow.Store(true) // 例如電腦正在編譯
	c.want(c.send("GET", "/api/state", nil), 200, &view)
	if !view.Host.Online {
		t.Error("剛剛還連得上，只是比較慢，不能當成沒開")
	}
	slow.Store(false)
	var failed struct{ Message string }
	c.want(c.send("POST", "/api/host/use", map[string]string{"copy": "fix-cart"}), 409, &failed)
	if failed.Message != "fix-cart 未執行" || seen.Load() != `POST /.devdomain/host/use {"copy":"fix-cart"}` {
		t.Errorf("沒有照原樣轉達：%q %q", failed.Message, seen.Load())
	}
	c.want(c.send("GET", "/api/host/log?project=a&after=12", nil), 200, nil)
	if seen.Load() != "GET /.devdomain/host/log?project=a&after=12 " {
		t.Errorf("網址後面的參數沒有帶過去：%q", seen.Load())
	}
	if w := c.send("POST", "/api/host/use", map[string]string{}, "Origin", "https://evil.test"); w.Code != http.StatusForbidden {
		t.Errorf("別的網站不能操作：%d", w.Code)
	}

	// 查資料的也要擋：網址裡寫別台電腦的資料夾，這台電腦就會連過去
	seen.Store("")
	for _, site := range []string{"cross-site", "same-site"} {
		if w := c.send("GET", "/api/host/stacks/look?folder=x", nil, "Sec-Fetch-Site", site); w.Code != http.StatusForbidden || seen.Load() != "" {
			t.Errorf("%s 不能讀：%d，轉達了 %q", site, w.Code, seen.Load())
		}
	}
	for _, site := range []string{"same-origin", "none"} {
		c.want(c.send("GET", "/api/host/log?project=a", nil, "Sec-Fetch-Site", site), 200, nil)
	}

	program.Close()
	start = time.Now()
	c.want(c.send("GET", "/api/state", nil), 200, &view)
	if view.Host.Online || time.Since(start) > time.Second {
		t.Errorf("devdomain-host 沒開時要馬上知道：%+v，花了 %s", view, time.Since(start))
	}
	var body struct{ Code, Message string }
	c.s.Engine.HostOS = "windows"
	w := c.send("POST", "/api/host/use", map[string]string{})
	if json.Unmarshal(w.Body.Bytes(), &body); w.Code != 503 || body.Code != "host-down" || !strings.Contains(body.Message, `.\devdomain up`) {
		t.Errorf("得到 %d %s", w.Code, w.Body)
	}
}

// 接到電腦上的資料夾：打錯字當場就說，資料夾後來不見了還是可以改其他設定。
func TestFolderSite(t *testing.T) {
	c := open(t, nil)
	var there atomic.Value
	there.Store([]string{`C:\work\docs`})
	program := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var asked, answer control.Reach
		json.NewDecoder(r.Body).Decode(&asked)
		answer.Ports = []int{}
		for _, folder := range asked.Folders {
			if slices.Contains(there.Load().([]string), folder) {
				answer.Folders = append(answer.Folders, folder)
			}
		}
		reply.JSON(w, http.StatusOK, answer)
	}))
	defer program.Close()
	c.s.Engine.HostPort = testkit.PortOf(t, program.URL)

	docs := func(domain, folder string) config.Site {
		s := site(domain)
		s.Type, s.Folder = config.TypeFiles, folder
		return s
	}
	refused := func(s config.Site, field, message string) {
		t.Helper()
		var body struct{ Problems config.Problems }
		w := c.send("POST", "/api/sites", siteBody{Site: s})
		if s.ID != "" {
			w = c.send("PUT", "/api/sites/"+s.ID, siteBody{Site: s})
		}
		if c.want(w, 422, &body); len(body.Problems) != 1 || body.Problems[0].Field != field || !strings.Contains(body.Problems[0].Message, message) {
			t.Errorf("要在 %s 說「%s」，得到 %v", field, message, body.Problems)
		}
	}
	saved := func(s config.Site) (out config.Site) {
		t.Helper()
		if s.ID == "" {
			c.want(c.send("POST", "/api/sites", siteBody{Site: s}), 200, &out)
		} else {
			c.want(c.send("PUT", "/api/sites/"+s.ID, siteBody{Site: s}), 200, &out)
		}
		return out
	}

	refused(docs("docs", `C:\work\docs`), "folder", "無法讀取電腦上的資料夾") // 沒有 devdomain-host 可以幫忙讀
	inside := saved(docs("inside", ""))                            // 空白是 sites 最上層
	c.s.Engine.HostToken = "secret"
	refused(docs("docs", ""), "folder", "尚未選擇資料夾")
	refused(docs("docs", `C:\work\nope`), "folder", "找不到這個資料夾")
	ruled := site("shop")
	ruled.Rules = []config.Rule{{Path: "/docs", Action: docs("x", `C:\work\nope`).Action}}
	refused(ruled, "rules[0].folder", "找不到這個資料夾")
	inside.Name = "改名稱"
	saved(inside) // 以前就存成這樣的不擋

	one := saved(docs("docs", `C:\work\docs`))
	reach := func(want string) {
		t.Helper()
		var got struct{ Reach map[string]string }
		for end := time.Now().Add(5 * time.Second); got.Reach[one.Folder] != want; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("要是 %q，得到 %v", want, got.Reach)
			}
			c.want(c.send("GET", "/api/state", nil), 200, &got)
		}
	}
	reach("ok")
	there.Store([]string{}) // 外接硬碟拔掉了
	one.Name = "文件"
	one = saved(one)
	reach("gone")
	one.Folder = `C:\work\other`
	refused(one, "folder", "找不到這個資料夾")

	one.Folder, one.Paused = "", true // 剛匯入的，還沒選
	one = saved(one)
	var body struct{ Problems config.Problems }
	if c.want(c.send("POST", "/api/sites/"+one.ID+"/start", nil), 422, &body); len(body.Problems) != 1 || !strings.Contains(body.Problems[0].Message, "尚未選擇資料夾") {
		t.Errorf("沒選好不能恢復，得到 %v", body.Problems)
	}
	one.Folder = `C:\work\docs`
	program.Close() // 問不到的時候不能擋
	one = saved(one)
	c.want(c.send("POST", "/api/sites/"+one.ID+"/start", nil), 200, nil)
}
