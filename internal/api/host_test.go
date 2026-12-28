package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type hostAnswer struct {
	Host struct {
		Enabled, Online bool
		State           struct{ Version string }
	}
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
			io.WriteString(w, `{"code":"failed","message":"fix-cart 沒有在跑"}`)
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
	if failed.Message != "fix-cart 沒有在跑" || seen.Load() != `POST /.devdomain/host/use {"copy":"fix-cart"}` {
		t.Errorf("沒有照原樣轉達：%q %q", failed.Message, seen.Load())
	}
	c.want(c.send("GET", "/api/host/log?project=a&after=12", nil), 200, nil)
	if seen.Load() != "GET /.devdomain/host/log?project=a&after=12 " {
		t.Errorf("網址後面的參數沒有帶過去：%q", seen.Load())
	}
	if w := c.send("POST", "/api/host/use", map[string]string{}, "Origin", "https://evil.test"); w.Code != http.StatusForbidden {
		t.Errorf("別的網站不能操作：%d", w.Code)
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
