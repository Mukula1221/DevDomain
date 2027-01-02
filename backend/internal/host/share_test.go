package host

import (
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/events"
	"devdomain/internal/host/control"
	"devdomain/internal/host/view"
)

// caddy 假裝是這台電腦上的 Caddy，後面接到 devdomain-host。
func caddy(t *testing.T) (to *string) {
	t.Helper()
	to = new(string)
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req, err := http.NewRequestWithContext(r.Context(), r.Method, *to+r.URL.RequestURI(), r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		req.Header, req.Host = r.Header.Clone(), r.Host
		res, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		defer res.Body.Close()
		for name, v := range res.Header {
			w.Header()[name] = v
		}
		w.WriteHeader(res.StatusCode)
		io.Copy(w, res.Body)
	}))
	t.Cleanup(s.Close)
	u, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	before := httpsPort
	t.Cleanup(func() { httpsPort = before })
	if httpsPort, err = strconv.Atoi(u.Port()); err != nil {
		t.Fatal(err)
	}
	return to
}

func TestShareProject(t *testing.T) {
	to := caddy(t)
	k, _, _ := remembered(t)
	*to = fmt.Sprintf("http://127.0.0.1:%d", k.o.Port)
	p := k.shop()
	_, at := k.happened(0)
	client := control.Local(k.o)
	ask := view.ShareRequest{Of: view.ProjectKey + p.ID, Domains: []view.ShareDomain{{Host: "shop.localhost"}, {Host: "api.shop.localhost"}}, For: time.Hour}
	var l view.Link
	if err := client.Call(events.With(t.Context(), events.Web), "POST", "share", ask, &l); err != nil {
		t.Fatal(err)
	}
	if s := k.state().Shares; len(s) != 1 || s[0].Host != "shop.localhost" || s[0].Address != "127.0.0.1" || l.Size == 0 || !strings.HasPrefix(l.Path, "M0 0h7") {
		t.Errorf("得到 %+v %+v", s, l)
	}

	jar, _ := cookiejar.New(nil)
	phone := &http.Client{Jar: jar, Transport: &http.Transport{DisableKeepAlives: true}}
	req, _ := http.NewRequest("GET", l.URL, nil)
	req.Header.Set("Accept", "text/html")
	res, err := phone.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(b), "shop.localhost") || res.Request.URL.Path != "/" || res.Header.Get("X-DevDomain-Page") != "stopped" {
		t.Errorf("還沒啟動的專案要說沒有在跑，得到 %d %s %s", res.StatusCode, res.Request.URL, b)
	}
	var again view.Link
	if err := client.Call(t.Context(), "GET", "share/"+l.ID, nil, &again); err != nil || again.URL != l.URL || again.Seen != 1 {
		t.Errorf("得到 %+v %v", again, err)
	}

	for _, d := range []view.ShareDomain{{Host: "old.test", HTTP: 8900}, {Host: "old.test", HTTP: k.o.Port}, {Host: "devdomain.localhost"}} {
		if err := client.Call(t.Context(), "POST", "share", view.ShareRequest{Domains: []view.ShareDomain{d}, For: time.Hour}, nil); err == nil {
			t.Errorf("%+v 不能分享", d)
		}
	}
	k.as(events.AI("x"), "DELETE", "share?of="+url.QueryEscape(ask.Of), nil)
	if len(k.state().Shares) != 0 {
		t.Error("還在分享")
	}
	k.wantHappened(at, "share web 開始分享 shop.localhost", "share ai:x 停止分享 shop.localhost")

	// 移除專案之後，畫面上就沒有地方可以關了
	k.as(events.Web, "POST", "share", ask)
	k.as(events.Web, "DELETE", "project/"+p.ID, nil)
	if s := k.state().Shares; len(s) != 0 {
		t.Errorf("專案移除了還在分享 %+v", s)
	}

	secret := l.URL[strings.LastIndex(l.URL, "/")+1:]
	lines, _ := k.happened(0)
	state := fmt.Sprintf("%+v", k.state())
	if strings.Contains(strings.Join(lines, "\n"), secret) || strings.Contains(state, secret) {
		t.Error("網址裡的那段字不能出現在事件和狀態")
	}
}
