package edge

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	client "net/smtp"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"devdomain/internal/edge/mailbox"
	"devdomain/internal/testkit/freeport"
	"devdomain/lang"
)

const letter = "From: shop <no-reply@shop.test>\r\nTo: amy@shop.test\r\nSubject: Welcome\r\n\r\nYour code is 4721.\r\n"

// receive 打開收信，回傳要寄到哪裡。
func (k *kit) receive(edit ...func(*Mail)) (at string) {
	k.t.Helper()
	k.plan.Mail = Mail{On: true, Port: freeport.Pick(k.t), Keep: 100, MaxSize: "1MB"}
	for _, f := range edit {
		f(&k.plan.Mail)
	}
	k.apply()
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(k.plan.Mail.Port))
}

// change 改收信的設定，其他的不變。
func (k *kit) change(edit func(*Mail)) {
	k.t.Helper()
	edit(&k.plan.Mail)
	k.apply()
}

func mailTo(t *testing.T, at, raw string, to ...string) error {
	t.Helper()
	return client.SendMail(at, nil, "no-reply@shop.test", to, []byte(raw))
}

func TestMail(t *testing.T) {
	k := open(t)
	if s := k.e.State().Mail; s.State != Paused || s.Total != 0 {
		t.Errorf("預設不收信：%+v", s)
	}
	at := k.receive()
	if err := mailTo(t, at, letter, "amy@shop.test", "hidden@shop.test"); err != nil {
		t.Fatal(err)
	}
	if s := k.e.State().Mail; s.State != Listening || s.Unread != 1 || s.Total != 1 {
		t.Errorf("得到 %+v", s)
	}
	k.change(func(m *Mail) { m.On = false })
	if err := mailTo(t, at, letter, "amy@shop.test"); err == nil {
		t.Error("停止之後不能還收得到")
	}
	if s := k.e.State().Mail; s.State != Paused || s.Total != 1 {
		t.Errorf("停止收信不會刪掉信：%+v", s)
	}
}

func TestMailSettings(t *testing.T) {
	k := open(t)
	at := k.receive(func(m *Mail) { m.MaxSize = "1KB" })
	if err := mailTo(t, at, letter+strings.Repeat("x", 2000), "a@b.c"); err == nil || !strings.Contains(err.Error(), "552") {
		t.Errorf("太大的不收，得到 %v", err)
	}
	k.change(func(m *Mail) { m.MaxSize = "1MB" })
	if err := mailTo(t, at, letter+strings.Repeat("x", 2000), "a@b.c"); err != nil {
		t.Errorf("改完馬上照新的：%v", err)
	}
	for range 3 {
		if err := mailTo(t, at, letter, "a@b.c"); err != nil {
			t.Fatal(err)
		}
	}
	k.change(func(m *Mail) { m.Keep = 2 })
	if s := k.e.State().Mail; s.Total != 2 {
		t.Errorf("改小之後馬上刪掉舊的：%+v", s)
	}
	old := at
	k.change(func(m *Mail) { m.Port = freeport.Pick(t) })
	if err := mailTo(t, net.JoinHostPort("127.0.0.1", strconv.Itoa(k.plan.Mail.Port)), letter, "a@b.c"); err != nil {
		t.Errorf("換了 port：%v", err)
	}
	if c, err := net.DialTimeout("tcp", old, time.Second); err == nil {
		c.Close()
		t.Error("舊的 port 要放掉")
	}
}

func TestMailPortIsTaken(t *testing.T) {
	k := open(t)
	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	k.receive(func(m *Mail) { m.Port = other.Addr().(*net.TCPAddr).Port })
	if s := k.e.State().Mail; s.State != Busy || s.Why == "" {
		t.Errorf("得到 %+v", s)
	}
	other.Close()
	k.until("對方放掉就接上", func() bool { return k.e.State().Mail.State == Listening })
	if !k.e.Uses(k.plan.Mail.Port) {
		t.Error("別人不能拿這個 port 去當臨時的")
	}
	if by := k.e.Holds(k.plan.Mail.Port); by == nil || !strings.Contains(by.String(), "信件") {
		t.Errorf("要說得出是誰拿著，得到 %v", by)
	}
}

// 重開之後信還在，也會繼續收。
func TestMailSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	keep := func(o *Options) { o.Dir, o.Save = dir, true }
	k := open(t, keep)
	at := k.receive()
	if err := mailTo(t, at, letter, "a@b.c"); err != nil {
		t.Fatal(err)
	}
	k.e.Close()
	k = open(t, keep)
	if s := k.e.State().Mail; s.State != Listening || s.Total != 1 {
		t.Errorf("得到 %+v", s)
	}
	if err := mailTo(t, at, letter, "a@b.c"); err != nil {
		t.Error(err)
	}
}

// 信件的資料夾有問題時，轉送要照樣能用。
func TestMailFolderIsBroken(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mail"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	k := open(t, func(o *Options) { o.Dir = dir })
	k.receive()
	if s := k.e.State().Mail; s.State != Broken || s.Why == "" {
		t.Errorf("得到 %+v", s)
	}
	if got := ask(t, k.add("a", nil, named(t, "db")), "x"); got != "db:x" {
		t.Errorf("得到 %q", got)
	}
}

// 很多寄信的套件看到可以加密就會加密，憑證不認得就寄不出來。所以要打開才說可以。
func TestMailTLS(t *testing.T) {
	ca := newAuthority(t)
	k := open(t)
	k.plan.Certs = map[string]Cert{"": ca.issue(t, time.Now().Add(time.Hour), "localhost")}
	offers := func(at string) (bool, *client.Client) {
		c, err := client.Dial(at)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		ok, _ := c.Extension("STARTTLS")
		return ok, c
	}
	if ok, _ := offers(k.receive()); ok {
		t.Error("沒有打開不能說可以加密")
	}
	ok, c := offers(k.receive(func(m *Mail) { m.TLS = true }))
	if !ok {
		t.Fatal("打開之後要說可以加密")
	}
	if err := c.StartTLS(&tls.Config{ServerName: "localhost", RootCAs: ca.pool}); err != nil {
		t.Error(err)
	}
	k.plan.Certs = nil
	at := k.receive(func(m *Mail) { m.TLS = true })
	if err := mailTo(t, at, letter, "a@b.c"); err != nil {
		t.Errorf("憑證還沒好時照樣收信，只是不能加密：%v", err)
	}
}

func TestMailNotifications(t *testing.T) {
	var mu sync.Mutex
	var told [][]string
	k := open(t, func(o *Options) {
		o.gather = time.Second // 太短的話，慢的電腦來不及在這段時間寄完三封
		o.Arrived = func(list []mailbox.Letter) {
			mu.Lock()
			defer mu.Unlock()
			var all []string
			for _, l := range list {
				all = append(all, l.Subject)
			}
			told = append(told, all)
		}
	})
	got := func() [][]string { mu.Lock(); defer mu.Unlock(); return slices.Clone(told) }
	at := k.receive()
	if err := mailTo(t, at, letter, "a@b.c"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1200 * time.Millisecond)
	if len(got()) != 0 {
		t.Error("沒有打開就不能跳")
	}
	k.change(func(m *Mail) { m.Notify = true })
	for range 3 {
		if err := mailTo(t, at, letter, "a@b.c"); err != nil {
			t.Fatal(err)
		}
	}
	k.until("合成一則", func() bool { return len(got()) == 1 })
	if len(got()[0]) != 3 {
		t.Errorf("得到 %v", got())
	}
	if err := mailTo(t, at, letter, "a@b.c"); err != nil {
		t.Fatal(err)
	}
	k.until("後來的再跳一次", func() bool { return len(got()) == 2 })
}

const fancy = "From: shop <no-reply@shop.test>\r\nSubject: Verify\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=x\r\n\r\n" +
	"--x\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<html><head><link rel=\"dns-prefetch\" href=\"//track.example.com\"><title>t</title></head><body><a href=\"https://shop.localhost/verify\" target=\"_top\">verify</a><img src=\"https://cdn.example.com/a.png\"></body></html>\r\n" +
	"--x\r\nContent-Type: text/html; name=\"evil.html\"\r\nContent-Disposition: attachment; filename*=UTF-8''%E7%99%BC%E7%A5%A8.html\r\n\r\n<script>alert(1)</script>\r\n--x--\r\n"

func TestMailHandler(t *testing.T) {
	k := open(t)
	s := httptest.NewServer(k.e.Handler(func(*http.Request) lang.Code { return lang.Source }))
	t.Cleanup(s.Close)
	at := k.receive()
	for _, raw := range []string{letter, fancy} {
		if err := mailTo(t, at, raw, "amy@shop.test"); err != nil {
			t.Fatal(err)
		}
	}
	var list MailList
	if call(t, s.URL, "GET", "/mail", nil, &list); len(list.Letters) != 2 || list.Letters[0].Subject != "Verify" || list.Total != 2 || list.Unread != 2 || list.More {
		t.Errorf("得到 %+v", list)
	}
	if call(t, s.URL, "GET", "/mail?q=4721", nil, &list); len(list.Letters) != 1 || list.Letters[0].Subject != "Welcome" || list.Total != 2 {
		t.Errorf("得到 %+v", list)
	}
	if call(t, s.URL, "GET", "/mail?limit=1", nil, &list); len(list.Letters) != 1 || !list.More {
		t.Errorf("得到 %+v", list)
	}
	var one MailDetail
	if call(t, s.URL, "GET", "/mail/2", nil, &one); one.Subject != "Verify" || !one.HTML || !one.Remote || len(one.Parts) != 1 || one.Parts[0].Name != "發票.html" || one.Message.Headers[0].Name != "From" || one.Read {
		t.Errorf("得到 %+v", one)
	}
	get := func(path string) (*http.Response, string) {
		t.Helper()
		res, err := http.Get(s.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}

	res, page := get("/mail/2/html")
	policy := res.Header.Get("Content-Security-Policy")
	for _, want := range []string{"sandbox allow-popups allow-popups-to-escape-sandbox;", "default-src 'none'", "form-action 'none'", "frame-ancestors 'self'"} {
		if !strings.Contains(policy, want) {
			t.Errorf("規則少了 %q：%s", want, policy)
		}
	}
	if strings.Contains(policy, "allow-scripts") || strings.Contains(policy, "allow-same-origin") || strings.Contains(policy, "http") {
		t.Errorf("信不能執行程式，也不能連到外面：%s", policy)
	}
	if strings.Contains(page, "track.example.com") || strings.Contains(page, "_top") || !strings.Contains(page, `<head><base target="_blank">`) || !strings.Contains(page, `href="https://shop.localhost/verify"`) {
		t.Errorf("得到 %s", page)
	}
	if res, _ := get("/mail/2/html?images=1"); !strings.Contains(res.Header.Get("Content-Security-Policy"), "img-src data: http: https:") {
		t.Errorf("得到 %s", res.Header.Get("Content-Security-Policy"))
	}
	if res, body := get("/mail/2/part/2"); !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment;") || !strings.Contains(res.Header.Get("Content-Disposition"), "%E7%99%BC%E7%A5%A8.html") || !strings.Contains(body, "alert(1)") {
		t.Errorf("附件一定是下載，不能打開：%v %q", res.Header, body)
	}
	if res, body := get("/mail/2/raw"); body != fancy || res.Header.Get("Content-Type") != "message/rfc822" || !strings.Contains(res.Header.Get("Content-Disposition"), "2.eml") || res.ContentLength != int64(len(fancy)) {
		t.Errorf("得到 %v %q", res.Header, body)
	}

	if status, _ := call(t, s.URL, "POST", "/mail/2/read", nil, nil); status != 200 {
		t.Errorf("得到 %d", status)
	}
	if call(t, s.URL, "GET", "/mail", nil, &list); list.Unread != 1 || !list.Letters[0].Read {
		t.Errorf("得到 %+v", list)
	}
	if status, _ := call(t, s.URL, "DELETE", "/mail/2", nil, nil); status != 200 {
		t.Errorf("得到 %d", status)
	}
	for _, path := range []string{"/mail/2", "/mail/2/html", "/mail/2/raw", "/mail/2/part/1", "/mail/1/part/9", "/mail/abc", "/mail/1/html"} {
		res, body := get(path)
		var failed struct{ Message string }
		if json.Unmarshal([]byte(body), &failed); res.StatusCode != http.StatusNotFound || failed.Message == "" {
			t.Errorf("%s 得到 %d %s", path, res.StatusCode, body)
		}
	}
	if status, _ := call(t, s.URL, "DELETE", "/mail", nil, nil); status != 200 || k.e.State().Mail.Total != 0 {
		t.Errorf("得到 %d", status)
	}
}

// 一次寄很多封，每一封都要在。
func TestManyMails(t *testing.T) {
	k := open(t)
	at := k.receive(func(m *Mail) { m.Keep = 500 })
	var wait sync.WaitGroup
	for i := range 10 {
		wait.Go(func() {
			for j := range 20 {
				if err := mailTo(t, at, fmt.Sprintf("Subject: %d-%d\r\n\r\nhi\r\n", i, j), "a@b.c"); err != nil {
					t.Error(err)
				}
			}
		})
	}
	start := time.Now()
	wait.Wait()
	t.Logf("200 封花了 %s", time.Since(start))
	if s := k.e.State().Mail; s.Total != 200 {
		t.Errorf("得到 %+v", s)
	}
}

// 正在寄的時候關掉，不能卡住。
func TestCloseWhileReceiving(t *testing.T) {
	k := open(t)
	c := dial(t, k.receive())
	io.WriteString(c, "HELO x\r\nMAIL FROM:<a@b.c>\r\nRCPT TO:<x@y.z>\r\nDATA\r\nhalf")
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	k.e.Close()
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("等了 %s", took)
	}
	if all, _ := filepath.Glob(filepath.Join(k.e.o.Dir, "mail", "*")); slices.ContainsFunc(all, func(f string) bool { return strings.Contains(f, "tmp") || strings.HasSuffix(f, ".eml") }) {
		t.Errorf("收到一半的不能留著：%v", all)
	}
}
