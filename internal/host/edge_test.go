package host

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/smtp"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/edge"
	"devdomain/internal/edge/mailbox"
	"devdomain/internal/host/control"
	"devdomain/internal/testkit/freeport"
)

func through(port, target int) edge.Plan {
	f := config.NewForward()
	f.ID, f.Name, f.Port, f.Targets = "f1", "測試資料庫", port, []string{"localhost:" + strconv.Itoa(target)}
	return edge.Plan{Forwards: []config.Forward{f}, Recent: 10, Grace: "1s"}
}

func (k *kit) forwards(plan edge.Plan) (s edge.State) {
	k.t.Helper()
	if err := control.Local(k.o).Call(k.t.Context(), "PUT", "edge", plan, &s); err != nil {
		k.t.Fatal(err)
	}
	return s
}

func (k *kit) forward() (d edge.Detail) {
	k.t.Helper()
	if err := control.Local(k.o).Call(k.t.Context(), "GET", "edge/forward/f1", nil, &d); err != nil {
		k.t.Fatal(err)
	}
	return d
}

// hello 從 port 讀一行。
func hello(port int) string {
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), time.Second)
	if err != nil {
		return err.Error()
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	line, _ := bufio.NewReader(c).ReadString('\n')
	return strings.TrimSpace(line)
}

func TestEdge(t *testing.T) {
	k := serve(t, t.TempDir())
	db, port := launch(t, "tcp", t.TempDir(), ""), freeport.Pick(t)
	plan := through(port, db.port)
	if s := k.forwards(plan); s.Forwards["f1"].State != edge.Listening || s.Revision != plan.Revision() {
		t.Fatalf("得到 %+v", s)
	}
	if got := hello(port); got != "hello" {
		t.Errorf("得到 %q", got)
	}
	k.until("看得到連線", 3*time.Second, func() bool { d := k.forward(); return d.Total == 1 && len(d.Recent) == 1 })
	for _, action := range []string{"edge", "edge/revision", "edge/forward/f1"} {
		res, err := http.Get("http://127.0.0.1:" + strconv.Itoa(k.o.Port) + control.Path + action)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Errorf("%s 沒有 token 卻得到 %d", action, res.StatusCode)
		}
	}
	info, err := os.Stat(k.o.Path("edge.json"))
	if err != nil || (os.PathSeparator == '/' && info.Mode().Perm() != 0o600) {
		t.Errorf("裡面有憑證的私鑰，只有自己能讀：%v %v", info, err)
	}
}

// container 沒開、電腦重開機，資料庫的轉送都要自己恢復。
func TestEdgeSurvivesRestart(t *testing.T) {
	db, port := launch(t, "tcp", t.TempDir(), ""), freeport.Pick(t)
	o := control.Options{Dir: t.TempDir(), Version: "0.0.0", Only: t.TempDir(), Port: freeport.Pick(t), HTTPSPort: httpsPort, UIPort: 8900, Listen: []string{"127.0.0.1"}}
	run := func(work func(k *kit)) {
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- Serve(ctx, o) }()
		k := &kit{t, o}
		k.until("啟動", 5*time.Second, func() bool { _, err := control.Local(o).State(t.Context()); return err == nil })
		work(k)
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	run(func(k *kit) { k.forwards(through(port, db.port)) })
	if got := hello(port); got == "hello" {
		t.Fatal("關掉之後不能還連得到")
	}
	run(func(k *kit) {
		if got := hello(port); got != "hello" {
			t.Errorf("得到 %q", got)
		}
	})
}

// port 被佔住時，要說是哪個程式。
func TestEdgeSaysWhoHasThePort(t *testing.T) {
	k := serve(t, t.TempDir())
	db, other := launch(t, "tcp", t.TempDir(), ""), launch(t, "tcp", t.TempDir(), "")
	k.forwards(through(other.port, db.port))
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if d := k.forward(); d.State != edge.Busy || !strings.Contains(d.Why, name) {
		t.Errorf("要說是 %s，得到 %+v", name, d.Status)
	}
	other.kill()
	k.until("對方放掉就接上", 5*time.Second, func() bool { return k.forward().State == edge.Listening })
	if got := hello(other.port); got != "hello" {
		t.Errorf("得到 %q", got)
	}
}

// 在 Windows 上，別人開在所有位址時還是可以再開 127.0.0.1 的同一個 port，連線會被搶過來。
func TestWhoCountsAsHolding(t *testing.T) {
	for addr, want := range map[string]bool{"0.0.0.0": true, "::": true, "127.0.0.1": true, "::1": true, "192.168.1.5": false, "::ffff:127.0.0.1": true, "fe80::1": false} {
		if got := reachesLocalhost(netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s 得到 %v", addr, got)
		}
	}
	for name, want := range map[string]string{"postgres": "postgres", "gvproxy": "container（gvproxy）", "com.docker.backend": "container（com.docker.backend）", "": "其他程式"} {
		if got := programName(name).String(); got != want {
			t.Errorf("%q 得到 %q", name, got)
		}
	}
}

// 點通知要直接看到那封信。
func TestMailNotice(t *testing.T) {
	k := serve(t, t.TempDir())
	c, p, opened := onPaper(t, k)
	web := httptest.NewServer(http.NotFoundHandler()) // 代替管理畫面，看的只是 port 有沒有開
	t.Cleanup(web.Close)
	c.o.UIPort = web.Listener.Addr().(*net.TCPAddr).Port
	one := mailbox.Letter{ID: 12, Subject: "歡迎加入 shop", From: "shop <no-reply@shop.test>", To: []string{"amy@shop.test"}}
	c.delivered([]mailbox.Letter{one})
	text, click := p.last()
	if text != "歡迎加入 shop：寄給 amy@shop.test" {
		t.Errorf("得到 %q", text)
	}
	click()
	c.delivered([]mailbox.Letter{one, {ID: 13, Subject: "重設密碼"}, {ID: 14}})
	text, click = p.last()
	if text != "收到 3 封信件：歡迎加入 shop、重設密碼、無標題" {
		t.Errorf("得到 %q", text)
	}
	click()
	page := "http://localhost:" + strconv.Itoa(c.o.UIPort)
	if want := []string{page + "/mail/12", page + "/mail"}; !slices.Equal(*opened, want) {
		t.Errorf("得到 %v，要的是 %v", *opened, want)
	}
	c.o.UIPort = 0 // cmd 版沒有管理畫面
	c.delivered([]mailbox.Letter{one})
	if text, click = p.last(); click != nil || !strings.Contains(text, "devdomain mail show 12") {
		t.Errorf("得到 %q", text)
	}
}

func TestMailIsStoredInHostFolder(t *testing.T) {
	k := serve(t, t.TempDir())
	port := freeport.Pick(t)
	k.forwards(edge.Plan{Mail: edge.Mail{On: true, Port: port, Keep: 10, MaxSize: "1MB"}, Grace: "1s"})
	if err := smtp.SendMail("127.0.0.1:"+strconv.Itoa(port), nil, "no-reply@shop.test", []string{"amy@shop.test"}, []byte("Subject: hi\r\n\r\nhello\r\n")); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(k.o.Path("mail/1.eml")); err != nil || string(b) != "Subject: hi\r\n\r\nhello\r\n" {
		t.Errorf("得到 %q %v", b, err)
	}
	var list edge.MailList
	if err := control.Local(k.o).Call(t.Context(), "GET", "mail", nil, &list); err != nil || len(list.Letters) != 1 {
		t.Errorf("得到 %+v %v", list, err)
	}
	for _, action := range []string{"mail", "mail/1", "mail/1/raw", "mail/1/html"} {
		res, err := http.Get("http://127.0.0.1:" + strconv.Itoa(k.o.Port) + control.Path + action)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Errorf("%s 沒有 token 卻得到 %d", action, res.StatusCode)
		}
	}
}

// 專案平常的 port 被轉送拿走時，專案那邊要說是哪一筆，不是「別的程式」。
func TestProjectSaysForwardHasItsPort(t *testing.T) {
	root, main, _ := shop(t)
	k := serve(t, root)
	db, usual := launch(t, "tcp", t.TempDir(), ""), freeport.Pick(t)
	launch(t, "http", filepath.Join(main, "web"), "front")
	k.until("專案出現", 5*time.Second, func() bool { return len(k.state().Projects) == 1 })
	p := k.state().Projects[0].Project
	p.Servers[0].Port, p.Servers[0].Remote, p.Servers[0].Away = usual, fmt.Sprintf("http://127.0.0.1:%d", db.port), true
	k.forwards(through(usual, db.port))
	k.send("PUT", "project", p)
	k.until("說是哪一筆", 5*time.Second, func() bool {
		c := k.state().Projects[0].Conflicts
		return len(c) == 1 && strings.Contains(c[0].By, "測試資料庫")
	})
}
