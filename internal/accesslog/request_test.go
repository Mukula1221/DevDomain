package accesslog

import (
	"path/filepath"
	"testing"
	"time"

	"devdomain/internal/host/control"
)

var here = Here{Addrs: []string{"192.168.127.254", "host.docker.internal"}, Host: 8901}

// parse 讀一行記錄。
func parse(t *testing.T, text string) Request {
	t.Helper()
	path := filepath.Join(t.TempDir(), "access.log")
	write(t, path, text+"\n")
	page, err := Requests(path, here, "", Filter{}, 10)
	if err != nil || len(page.Entries) != 1 {
		t.Fatalf("讀到 %d 筆，%v", len(page.Entries), err)
	}
	return page.Entries[0]
}

func TestEveryField(t *testing.T) {
	got := parse(t, `{"level":"info","ts":1798235039.25,"logger":"http.log.access.log0","msg":"handled request","request":{"remote_ip":"10.88.0.1","remote_port":"50538","client_ip":"10.88.0.1","proto":"HTTP/2.0","method":"POST","host":"API.shop.localhost:8443","uri":"/cart?id=3"},"bytes_read":7,"user_id":"dev","duration":0.0125,"size":12,"status":502,`+
		`"dd_ref":"https://shop.localhost/a","dd_ua":"curl/8","dd_tls":"tls1.3","dd_id":"13eb8fa6-109f-4fbc-9290-15d73ef6afc3","dd_page":"","dd_type":"","dd_at":"localhost:53211; branch=fix-cart","dd_up_ms":9.5,"dd_up":"192.168.127.254:8901","dd_page":"stopped","dd_type":"text/html","dd_err":"connection refused"}`)
	want := Request{
		Time: time.UnixMilli(1798235039250), Host: "api.shop.localhost", Method: "POST", URI: "/cart?id=3", Status: 502, Millis: 12.5, Size: 12,
		UUID: "13eb8fa6-109f-4fbc-9290-15d73ef6afc3", Port: 8443, Received: 7, Wait: 9.5, Target: "localhost:53211", Branch: "fix-cart", Proto: "HTTP/2.0", TLS: "tls1.3",
		IP: "10.88.0.1", User: "dev", Agent: "curl/8", Referer: "https://shop.localhost/a", Type: "text/html", Page: "stopped", Error: "connection refused",
	}
	if !got.Time.Equal(want.Time) {
		t.Errorf("時間是 %v", got.Time)
	}
	if got.Time = want.Time; got != want {
		t.Errorf("得到\n%+v\n要的是\n%+v", got, want)
	}
	if url := got.URL(); url != "https://api.shop.localhost:8443/cart?id=3" {
		t.Errorf("網址是 %s", url)
	}
}

func TestTarget(t *testing.T) {
	for _, c := range []struct{ up, at, page, target, branch string }{
		{"192.168.127.254:5174", "", "", "localhost:5174", ""}, // Caddy 直接連的，換回使用者填的寫法
		{"host.docker.internal:80", "", "", "localhost:80", ""},
		{"127.0.0.1:9000", "", "", "localhost:9000", ""},
		{"[::1]:9000", "", "", "localhost:9000", ""},
		{"nas.local:8080", "", "unreachable", "nas.local:8080", ""},
		{"192.168.127.254:8901", "localhost:3000", "", "localhost:3000", ""},
		{"192.168.127.254:8901", "test.example.com:443", "", "test.example.com:443", ""},
		{"192.168.127.254:8901", "devdomain", "stopped", "", ""}, // devdomain-host 自己回答的
		{"192.168.127.254:8901", "", "nohost", "", ""},           // devdomain-host 沒開，不是真正的目標
		{"192.168.127.254:8901", "", "", "", ""},
		{"/run/devdomain/filter.sock", "localhost:4000; branch=a", "", "localhost:4000", "a"},
		{"/run/devdomain/filter.sock", "", "", "", ""}, // 看不懂的位址當作不知道
		{"unix//run/devdomain/filter.sock", "whatever", "", "", ""},
		{"unix//run/devdomain/to/ab12cd34.5173.sock", "", "", "localhost:5173", ""}, // 每個目標各有一個 socket，最後面是 port
		{"/run/devdomain/to/ab12cd34.5173.sock", "", "unreachable", "localhost:5173", ""},
		{"/run/devdomain/to/ab12cd34.5173.sock", "localhost:53211; branch=a", "", "localhost:53211", "a"}, // 對方自己說的比較準
		{"/run/devdomain/to/ab12cd34.99999.sock", "", "", "", ""},
		{"nas.local:8080", "<b>假的</b>", "", "nas.local:8080", ""}, // 伺服器自己送的不算
		{"", "", "", "", ""},
	} {
		if got := here.Served(c.up, c.at); got.Target != c.target || got.Branch != c.branch || got.By != "" {
			t.Errorf("%q %q 得到 %+v，要的是 %q %q", c.up, c.at, got, c.target, c.branch)
		}
	}
}

// 假回應、快取這些是中間層回答的，沒有接到伺服器，但是跟 DevDomain 的說明頁不一樣。
func TestAnsweredByTheFilter(t *testing.T) {
	line := func(up, at string) string {
		return `{"level":"info","ts":1798235039.25,"request":{"method":"GET","host":"shop.localhost","uri":"/"},"duration":0.0125,"size":12,"status":200,"dd_id":"x","dd_up":"` + up + `","dd_at":"` + at + `"}`
	}
	for _, by := range []string{control.ByMock, control.ByCache, control.ByLimit, control.ByNetwork} {
		if got := parse(t, line("/run/devdomain/filter.sock", by)); got.By != by || got.Target != "" {
			t.Errorf("%s 得到 %+v", by, got)
		}
	}
	for _, up := range []string{"nas.local:8080", "/run/devdomain/to/ab12cd34.5173.sock"} { // 伺服器自己送的不算
		if got := parse(t, line(up, control.ByMock)); got.By != "" || got.Target == "" {
			t.Errorf("%s 得到 %+v", up, got)
		}
	}
}

// container 裡看到的是出口的位址，要說成這台電腦。
func TestFromThisComputer(t *testing.T) {
	h := Here{Gateway: "10.89.4.1"}
	for ip, want := range map[string]string{"10.89.4.1": "127.0.0.1", "127.0.0.1": "127.0.0.1", "::1": "127.0.0.1", "10.89.4.7": "10.89.4.7", "192.168.1.20": "192.168.1.20", "": ""} {
		if got := h.From(ip); got != want {
			t.Errorf("%q 得到 %q", ip, got)
		}
		if got := (Here{}).From(ip); ip == "10.89.4.1" && got != ip {
			t.Errorf("不知道出口是哪個時照原樣，得到 %q", got)
		}
	}
}

func TestOldAndCutRecords(t *testing.T) {
	old := parse(t, `{"level":"info","ts":1798235039.25,"request":{"method":"GET","host":"shop.localhost","uri":"/"},"duration":0.0125,"size":12,"status":200}`)
	if old.Target != "" || old.UUID != "" || old.Cut() || old.Failed() || old.URL() != "https://shop.localhost/" {
		t.Errorf("以前的記錄要讀得到：%+v", old)
	}
	cut := parse(t, `{"level":"info","ts":1798235039.25,"request":{"method":"GET","host":"shop.localhost","uri":"/events"},"duration":0,"size":90,"status":200,"dd_ua":"curl/8","dd_id":"x","dd_tls":""}`)
	if !cut.Cut() || cut.Failed() || cut.URL() != "http://shop.localhost/events" {
		t.Errorf("傳到一半斷線的：%+v", cut)
	}
}

func TestKinds(t *testing.T) {
	for _, c := range []struct {
		r                   Request
		failed, gone, stays bool
	}{
		{Request{Status: 200, Millis: 1}, false, false, false}, {Request{Status: 304, Millis: 1}, false, false, false}, {Request{Status: 404, Millis: 1}, true, false, false},
		{Request{Status: 499, Millis: 1}, true, true, false}, {Request{Status: 0, Millis: 1}, true, true, false}, {Request{Status: 101, Millis: 9e6}, false, false, true},
		{Request{Status: 200, Millis: 1, Type: "text/event-stream; charset=utf-8"}, false, false, true},
	} {
		if c.r.Failed() != c.failed || c.r.Gone() != c.gone || c.r.Stays() != c.stays {
			t.Errorf("%+v 得到 %v %v %v", c.r, c.r.Failed(), c.r.Gone(), c.r.Stays())
		}
	}
}
