package api

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/smtp"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/edge"
	"devdomain/internal/host/control"
	"devdomain/internal/host/view"
	"devdomain/internal/reply"
	"devdomain/internal/testkit"
	"devdomain/internal/testkit/freeport"
	"devdomain/lang"
)

// openEdge 用真的 Edge 當成電腦上的 devdomain-host。stop 是把它停掉。
func openEdge(t *testing.T) (c *client, e *edge.Edge, stop func()) {
	c = open(t, nil)
	e, err := edge.New(edge.Options{Dir: t.TempDir(), Listen: []string{"127.0.0.1"}, Retry: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	mux := http.NewServeMux()
	mux.HandleFunc(control.Path+"state", func(w http.ResponseWriter, _ *http.Request) { reply.JSON(w, 200, view.State{Version: "0.0.0"}) })
	h := http.StripPrefix(strings.TrimSuffix(control.Path, "/"), e.Handler(func(r *http.Request) lang.Code { return lang.Code(r.Header.Get(control.LangHeader)) }))
	for _, path := range edge.Paths {
		mux.Handle(control.Path+path, h)
	}
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	c.s.Engine.HostPort, c.s.Engine.HostToken = testkit.PortOf(t, s.URL), "secret"
	return c, e, s.Close
}

// greeter 每條連線都說一句話。
func greeter(t *testing.T, text string) (port int) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			fmt.Fprintln(c, text)
			c.Close()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

func lineFrom(port int) string {
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), time.Second)
	if err != nil {
		return err.Error()
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	line, _ := bufio.NewReader(c).ReadString('\n')
	return strings.TrimSpace(line)
}

type edgeAnswer struct {
	Edge struct {
		By       string
		Online   bool
		State    *edge.State
		Services map[string]string
	}
	Config config.Config
}

func TestForwardLifecycle(t *testing.T) {
	c, _, stop := openEdge(t)
	db, port := greeter(t, "hello"), freeport.Pick(t)
	body := map[string]any{"name": "快取", "port": port, "targets": []string{fmt.Sprintf("localhost:%d", db)}}
	var f config.Forward
	c.want(c.send("POST", "/api/forwards", body), 200, &f)
	if f.ID == "" || f.Rev != 1 || f.Protocol != config.TCP || f.Options.MaxConns != 1000 {
		t.Fatalf("少填的要用預設值：%+v", f)
	}
	if got := lineFrom(port); got != "hello" {
		t.Errorf("存好就要連得到，得到 %q", got)
	}

	var bad reply.Error
	c.want(c.send("POST", "/api/forwards", body), 422, &bad)
	if bad.Problems[0].Field != "port" || !strings.Contains(bad.Problems[0].Message, "快取") {
		t.Errorf("得到 %+v", bad)
	}
	old := f
	f.Targets = []string{"redis.internal:6379"}
	c.want(c.send("PUT", "/api/forwards/"+f.ID, f), 200, &f)
	c.want(c.send("PUT", "/api/forwards/"+f.ID, old), 409, &bad)
	if bad.Code != "stale-forward" {
		t.Errorf("得到 %+v", bad)
	}

	var got edgeAnswer
	c.want(c.send("GET", "/api/state", nil), 200, &got)
	if e := got.Edge; e.By != "host" || !e.Online || e.State.Forwards[f.ID].State != edge.Listening || e.Services[f.ID] != "Redis" || len(got.Config.Forwards) != 1 {
		t.Errorf("得到 %+v", e)
	}
	var d edge.Detail
	c.want(c.send("GET", "/api/forwards/"+f.ID, nil), 200, &d)
	if d.Total != 1 || len(d.Recent) != 1 {
		t.Errorf("得到 %+v", d)
	}
	c.want(c.send("POST", "/api/forwards/"+f.ID+"/check", nil), 200, nil)
	c.want(c.send("POST", "/api/forwards/"+f.ID+"/pause", nil), 200, nil)
	if got := lineFrom(port); got == "hello" {
		t.Error("暫停之後不能還連得到")
	}
	c.want(c.send("POST", "/api/forwards/"+f.ID+"/start", nil), 200, nil)
	c.want(c.send("POST", "/api/forwards/"+f.ID+"/dance", nil), 404, nil)
	if w := c.send("POST", "/api/forwards/"+f.ID+"/pause", nil, "Origin", "https://evil.test"); w.Code != http.StatusForbidden {
		t.Errorf("別的網站不能操作：%d", w.Code)
	}

	stop() // 背景程式停掉了
	c.want(c.send("GET", "/api/state", nil), 200, &got)
	if got.Edge.Online || got.Edge.By != "host" {
		t.Errorf("得到 %+v", got.Edge)
	}
	c.want(c.send("GET", "/api/forwards/"+f.ID, nil), 503, nil)
	c.want(c.send("DELETE", "/api/forwards/"+f.ID, nil), 200, nil)
	c.want(c.send("DELETE", "/api/forwards/"+f.ID, nil), 404, &bad)
	if bad.Code != "gone" {
		t.Errorf("得到 %+v", bad)
	}
}

const verify = "From: shop <no-reply@shop.test>\r\nSubject: Verify\r\nContent-Type: multipart/mixed; boundary=x\r\n\r\n" +
	"--x\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>Your code is 4721 <a href=\"https://shop.localhost/verify\">verify</a><script>parent.document.title='x'</script></p>\r\n" +
	"--x\r\nContent-Type: application/pdf; name=\"invoice.pdf\"\r\nContent-Disposition: attachment\r\n\r\n%PDF\r\n--x--\r\n"

func TestMail(t *testing.T) {
	c, _, stop := openEdge(t)
	port := freeport.Pick(t)
	s := config.DefaultSettings()
	s.MailPort = port
	c.want(c.send("PUT", "/api/settings", s), 200, nil)
	c.want(c.send("POST", "/api/mail/start", nil), 200, nil)
	if err := smtp.SendMail("127.0.0.1:"+strconv.Itoa(port), nil, "no-reply@shop.test", []string{"amy@shop.test"}, []byte(verify)); err != nil {
		t.Fatal(err)
	}
	var state edgeAnswer
	c.want(c.send("GET", "/api/state", nil), 200, &state)
	if m := state.Edge.State.Mail; m.State != edge.Listening || m.Unread != 1 || !state.Config.Settings.MailOn {
		t.Errorf("得到 %+v", m)
	}
	var list edge.MailList
	c.want(c.send("GET", "/api/mail?q=4721", nil), 200, &list)
	if len(list.Letters) != 1 || list.Letters[0].Subject != "Verify" {
		t.Fatalf("得到 %+v", list)
	}
	if c.want(c.send("GET", "/api/mail?q=nothing", nil), 200, &list); len(list.Letters) != 0 || list.Total != 1 {
		t.Errorf("得到 %+v", list)
	}
	var one edge.MailDetail
	c.want(c.send("GET", "/api/mail/1", nil), 200, &one)
	if !one.HTML || len(one.Parts) != 1 || one.To[0] != "amy@shop.test" {
		t.Errorf("得到 %+v", one)
	}

	page := c.send("GET", "/api/mail/1/html", nil)
	policy := page.Header().Get("Content-Security-Policy")
	if page.Code != 200 || !strings.HasPrefix(policy, "sandbox allow-popups allow-popups-to-escape-sandbox; default-src 'none'") || page.Header().Get("X-Content-Type-Options") != "nosniff" || page.Header().Get("X-DNS-Prefetch-Control") != "off" || !strings.Contains(page.Body.String(), "4721") {
		t.Errorf("得到 %d %v", page.Code, page.Header())
	}
	if list := page.Header().Values("Content-Security-Policy"); len(list) != 1 {
		t.Errorf("不能跟管理畫面的規則混在一起：%v", list)
	}
	if policy := c.send("GET", "/api/mail/1/html?images=1", nil).Header().Get("Content-Security-Policy"); !strings.Contains(policy, "img-src data: http: https:") {
		t.Errorf("得到 %s", policy)
	}
	file := c.send("GET", "/api/mail/1/part/2", nil)
	if file.Body.String() != "%PDF" || file.Header().Get("Content-Type") != "application/pdf" || file.Header().Get("Content-Disposition") != "attachment; filename=invoice.pdf" {
		t.Errorf("得到 %q %v", file.Body, file.Header())
	}
	if raw := c.send("GET", "/api/mail/1/raw", nil); raw.Body.String() != verify || !strings.Contains(raw.Header().Get("Content-Security-Policy"), "default-src 'self'") {
		t.Errorf("得到 %q %v", raw.Body, raw.Header())
	}
	c.want(c.send("POST", "/api/mail/1/read", nil), 200, nil)
	if c.want(c.send("GET", "/api/mail", nil), 200, &list); list.Unread != 0 {
		t.Errorf("得到 %+v", list)
	}
	for _, path := range []string{"/api/mail/1/read", "/api/mail/stop", "/api/mail/start"} {
		if w := c.send("POST", path, nil, "Origin", "https://evil.test"); w.Code != http.StatusForbidden {
			t.Errorf("別的網站不能操作 %s：%d", path, w.Code)
		}
	}
	for _, path := range []string{"/api/mail/9", "/api/mail/9/html", "/api/mail/9/raw", "/api/mail/1/part/9", "/api/mail/..%2fedge", "/api/mail/abc"} {
		c.want(c.send("GET", path, nil), 404, nil)
	}
	c.want(c.send("DELETE", "/api/mail/1", nil), 200, nil)
	c.want(c.send("DELETE", "/api/mail/1", nil), 404, nil)
	c.want(c.send("DELETE", "/api/mail", nil), 200, nil)
	c.want(c.send("POST", "/api/mail/stop", nil), 200, nil)
	if err := smtp.SendMail("127.0.0.1:"+strconv.Itoa(port), nil, "a@b.c", []string{"a@b.c"}, []byte(verify)); err == nil {
		t.Error("停止之後不能還收得到")
	}
	stop()
	c.want(c.send("GET", "/api/mail", nil), 503, nil)
}

// AI 工具要能確認「有沒有寄出驗證信」，但是看不到 token 和 email。
func TestAssistantReadsMail(t *testing.T) {
	c, _, stop := openEdge(t)
	c.s.Engine.MCPWait, c.s.Engine.MCPMaxText = 5*time.Second, 20_000
	c.good("read_mail", nil, "沒有在收信", "「信件」", "開始收信")
	s := config.DefaultSettings()
	s.MailOn, s.MailPort = true, freeport.Pick(t)
	c.want(c.send("PUT", "/api/settings", s), 200, nil)
	c.good("read_mail", nil, "還沒有收到信", "localhost", strconv.Itoa(s.MailPort))
	send := func(raw string, to ...string) {
		t.Helper()
		if err := smtp.SendMail("127.0.0.1:"+strconv.Itoa(s.MailPort), nil, "no-reply@shop.test", to, []byte(raw)); err != nil {
			t.Fatal(err)
		}
	}
	send(verify, "amy@shop.test")
	send("Subject: Reset password\r\n\r\nOpen https://shop.localhost/reset?token=abcdef123456\r\n", "bob@shop.test", "amy@shop.test")

	c.good("read_mail", nil, "2  ", "Reset password", "1  ", "Verify", "!amy@shop.test", "!no-reply@")
	c.good("read_mail", args{"to": "bob@shop.test"}, "Reset password", "!Verify")
	c.good("read_mail", args{"to": "BOB@shop.test"}, "Reset password")
	c.good("read_mail", args{"to": "bob"}, "沒有符合", "!Reset") // 要寫完整的，不能一個字一個字試
	c.good("read_mail", args{"search": "verify"}, "Verify", "!Reset password")
	c.good("read_mail", args{"search": "abcdef"}, "沒有符合") // 遮掉的內容不能用搜尋試出來
	c.good("read_mail", args{"search": "bob@"}, "沒有符合")
	c.good("read_mail", args{"count": 1}, "Reset password", "!Verify")
	c.good("read_mail", args{"id": 2}, "標題：Reset password", "https://shop.localhost/reset?token=<已遮蔽:密鑰>", "!abcdef123456", "!bob@")
	c.good("read_mail", args{"id": 1}, "標題：Verify", "Your code is 4721", "https://shop.localhost/verify", "invoice.pdf", "4 B", "只有網頁格式", "!parent.document")
	c.bad("read_mail", args{"id": 9}, "已經刪掉")
	c.bad("read_mail", args{"id": -1}, "id")

	c.s.Engine.MCPMaxText = 100
	send("Subject: long\r\n\r\nstart "+strings.Repeat("filler ", 100)+"end\r\n", "amy@shop.test")
	c.good("read_mail", args{"id": 3}, "後面太長", "start", "!end")

	var list edge.MailList
	if c.want(c.send("GET", "/api/mail", nil), 200, &list); list.Unread != 3 {
		t.Errorf("AI 看過不算使用者看過：%+v", list)
	}
	stop()
	c.bad("read_mail", nil, "背景程式沒有在跑")
}

// 只用 container 跑的時候，管理程式自己轉送。
func TestForwardWithoutHost(t *testing.T) {
	c := open(t, nil)
	e, err := edge.New(edge.Options{Dir: t.TempDir(), Listen: []string{"127.0.0.1"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	l, err := net.Listen("unix", c.s.Engine.EdgeSocket())
	if err != nil {
		t.Fatal(err)
	}
	s := &http.Server{Handler: http.StripPrefix(strings.TrimSuffix(control.Path, "/"), e.Handler(func(*http.Request) lang.Code { return lang.Source }))}
	go s.Serve(l)
	t.Cleanup(func() { s.Close() })

	port := freeport.Pick(t)
	var f config.Forward
	c.want(c.send("POST", "/api/forwards", map[string]any{"port": port, "targets": []string{fmt.Sprint(greeter(t, "inside"))}}), 200, &f)
	if got := lineFrom(port); got != "inside" {
		t.Errorf("得到 %q", got)
	}
	var got edgeAnswer
	c.want(c.send("GET", "/api/state", nil), 200, &got)
	if got.Edge.By != "container" || !got.Edge.Online || got.Edge.State.Forwards[f.ID].State != edge.Listening {
		t.Errorf("得到 %+v", got.Edge)
	}
}
