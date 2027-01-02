package smtp

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	client "net/smtp"
	"strings"
	"sync"
	"testing"
	"time"
)

type mail struct {
	from string
	to   []string
	body string
}

type inbox struct {
	t    *testing.T
	s    Settings
	mu   sync.Mutex
	got  []mail
	stop context.CancelFunc
	ctx  context.Context
}

// open 準備好收信。edit 可以改設定。
func open(t *testing.T, edit ...func(*Settings)) *inbox {
	b := &inbox{t: t}
	b.ctx, b.stop = context.WithCancel(t.Context())
	b.s = Settings{Name: "foo.com", MaxSize: 1 << 20, Deliver: func(from string, to []string, r io.Reader) (string, error) {
		body, err := io.ReadAll(r)
		if err != nil {
			return "", err
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		b.got = append(b.got, mail{from, to, string(body)})
		return fmt.Sprint(len(b.got)), nil
	}}
	for _, f := range edit {
		f(&b.s)
	}
	return b
}

func (b *inbox) mails() []mail {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.got
}

// connect 開一條連線，另一頭是收信的。
func (b *inbox) connect() net.Conn {
	b.t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		b.t.Fatal(err)
	}
	defer l.Close()
	taken := make(chan struct{})
	go func() {
		c, err := l.Accept()
		close(taken)
		if err == nil {
			Talk(b.ctx, c, b.s)
		}
	}()
	c, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		b.t.Fatal(err)
	}
	<-taken // 還沒接起來就關掉 l 的話，macOS 會把等著的連線切斷
	b.t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(5 * time.Second))
	return c
}

// talk 照著對話跑。C: 是送出去的，S: 是要收到的，只比對開頭。
func (b *inbox) talk(c net.Conn, script string) {
	b.t.Helper()
	r := bufio.NewReader(c)
	for line := range strings.Lines(strings.TrimSpace(script)) {
		line = strings.TrimSpace(line)
		text := strings.TrimPrefix(line[2:], " ")
		if strings.HasPrefix(line, "C:") {
			io.WriteString(c, text+"\r\n")
			continue
		}
		got, err := r.ReadString('\n')
		if err != nil || !strings.HasPrefix(got, text) || !strings.HasSuffix(got, "\r\n") {
			b.t.Fatalf("要收到 %q，得到 %q %v", text, got, err)
		}
	}
}

// RFC 5321 附錄 D.1。沒有 550，因為這裡每個收件人都收。
func TestTypicalTransaction(t *testing.T) {
	b := open(t)
	b.talk(b.connect(), `
S: 220 foo.com
C: EHLO bar.com
S: 250-foo.com greets bar.com
S: 250-PIPELINING
S: 250-SIZE 1048576
S: 250-8BITMIME
S: 250-SMTPUTF8
S: 250 AUTH PLAIN LOGIN
C: MAIL FROM:<Smith@bar.com>
S: 250 OK
C: RCPT TO:<Jones@foo.com>
S: 250 OK
C: RCPT TO:<Brown@foo.com>
S: 250 OK
C: DATA
S: 354
C: Blah blah blah...
C: ...etc. etc. etc.
C: .
S: 250 OK
C: QUIT
S: 221 foo.com`)
	got := b.mails()
	if len(got) != 1 || got[0].from != "Smith@bar.com" || strings.Join(got[0].to, " ") != "Jones@foo.com Brown@foo.com" {
		t.Fatalf("得到 %+v", got)
	}
	// 行首的第一個點是傳輸時加的，要拿掉（4.5.2）
	if got[0].body != "Blah blah blah...\r\n..etc. etc. etc.\r\n" {
		t.Errorf("得到 %q", got[0].body)
	}
}

// 附錄 D.2：RSET 之後，寄件人和收件人都要重來。
func TestAborted(t *testing.T) {
	b := open(t)
	b.talk(b.connect(), `
S: 220
C: HELO bar.com
S: 250 foo.com
C: MAIL FROM:<Smith@bar.com>
S: 250
C: RCPT TO:<Jones@foo.com>
S: 250
C: RSET
S: 250
C: RCPT TO:<Jones@foo.com>
S: 503
C: DATA
S: 503
C: QUIT
S: 221`)
	if len(b.mails()) != 0 {
		t.Errorf("得到 %+v", b.mails())
	}
}

func TestOrderOfCommands(t *testing.T) {
	b := open(t)
	b.talk(b.connect(), `
S: 220
C: NOOP
S: 250
C: RSET
S: 250
C: VRFY Crispin
S: 252
C: EXPN list
S: 502
C: HELP
S: 214
C: MAIL FROM:<a@b.c>
S: 503
C: EHLO
S: 501
C: ehlo Bar.com
S: 250-foo.com
S: 250-
S: 250-
S: 250-
S: 250-
S: 250
C: RCPT TO:<a@b.c>
S: 503
C: DATA
S: 503
C: mail from:<a@b.c>
S: 250
C: MAIL FROM:<other@b.c>
S: 503
C: DATA
S: 503
C: rcpt to:<x@y.z>
S: 250
C: HELO again.com
S: 250
C: DATA
S: 503
C: FLY
S: 500
C: STARTTLS
S: 502
C: QUIT
S: 221`)
}

func TestAddresses(t *testing.T) {
	b := open(t)
	b.talk(b.connect(), `
S: 220
C: HELO x
S: 250
C: MAIL FROM:<>
S: 250
C: RCPT TO:<postmaster>
S: 250
C: RCPT TO: <space@y.z>
S: 250
C: RCPT TO:<@relay.test,@other.test:routed@y.z>
S: 250
C: RCPT TO:bare@y.z
S: 250
C: RCPT TO:<"odd one"@y.z>
S: 250
C: RCPT TO:<nobody>
S: 501
C: RCPT TO:<>
S: 501
C: RCPT TO
S: 501
C: RCPT TO:<x@y.z> NOTIFY=NEVER
S: 555
C: DATA
S: 354
C: hi
C: .
S: 250
C: MAIL FROM:<a@b.c> SIZE=2000000
S: 552
C: MAIL FROM:<a@b.c> SIZE=abc
S: 501
C: MAIL FROM:<a@b.c> FOO=1
S: 555
C: MAIL FROM:<測試@例子.test> SIZE=100 BODY=8BITMIME SMTPUTF8
S: 250
C: QUIT
S: 221`)
	got := b.mails()
	if len(got) != 1 || got[0].from != "" || strings.Join(got[0].to, "|") != `postmaster|space@y.z|routed@y.z|bare@y.z|"odd one"@y.z` {
		t.Errorf("得到 %+v", got)
	}
}

// RFC 4954 的例子。帳號密碼填什麼都可以。
func TestAuth(t *testing.T) {
	b := open(t)
	hello := `
S: 220
C: EHLO client.example.com
S: 250-
S: 250-
S: 250-
S: 250-
S: 250-
S: 250 AUTH PLAIN LOGIN
`
	for name, script := range map[string]string{
		"PLAIN 一次送完": `
C: AUTH PLAIN dGVzdAB0ZXN0ADEyMzQ=
S: 235
C: AUTH PLAIN dGVzdAB0ZXN0ADEyMzQ=
S: 503`,
		"PLAIN 分兩次": `
C: AUTH PLAIN
S: 334
C: dGVzdAB0ZXN0ADEyMzQ=
S: 235`,
		"LOGIN": `
C: AUTH LOGIN
S: 334 VXNlcm5hbWU6
C: dGVzdA==
S: 334 UGFzc3dvcmQ6
C: MTIzNA==
S: 235`,
		"LOGIN 先給帳號": `
C: AUTH LOGIN dGVzdA==
S: 334 UGFzc3dvcmQ6
C: MTIzNA==
S: 235`,
		"取消": `
C: AUTH PLAIN
S: 334
C: *
S: 501`,
		"不是 base64": `
C: AUTH PLAIN !!!
S: 501`,
		"沒有這種": `
C: AUTH CRAM-MD5
S: 504
C: AUTH
S: 501`,
		"寄到一半不能登入": `
C: MAIL FROM:<a@b.c>
S: 250
C: AUTH PLAIN dGVzdAB0ZXN0ADEyMzQ=
S: 503`,
	} {
		t.Run(name, func(t *testing.T) {
			b.talk(b.connect(), hello+strings.TrimSpace(script)+"\nC: QUIT\nS: 221")
		})
	}
}

// 一次送好幾個指令，回答要照順序，而且不能漏。
func TestPipelining(t *testing.T) {
	b := open(t)
	c := b.connect()
	io.WriteString(c, "EHLO x\r\nMAIL FROM:<a@b.c>\r\nRCPT TO:<x@y.z>\r\nDATA\r\n")
	time.Sleep(50 * time.Millisecond)
	io.WriteString(c, "one\r\n.\r\nMAIL FROM:<d@e.f>\r\nRCPT TO:<x@y.z>\r\nDATA\r\n")
	time.Sleep(50 * time.Millisecond)
	io.WriteString(c, "two\r\n.\r\nQUIT\r\n")
	all, err := io.ReadAll(c)
	if err != nil {
		t.Fatal(err)
	}
	codes := ""
	for line := range strings.Lines(string(all)) {
		if line[3] == ' ' {
			codes += line[:3] + " "
		}
	}
	if codes != "220 250 250 250 354 250 250 250 354 250 221 " || len(b.mails()) != 2 || b.mails()[1].body != "two\r\n" {
		t.Errorf("得到 %s，收到 %+v", codes, b.mails())
	}
}

// 信的結尾只認 CRLF . CRLF。內文單獨用 LF 換行，裡面又有一行只有一個點時，不能把信切成兩封。
func TestBareLineFeedDoesNotSplitMail(t *testing.T) {
	b := open(t)
	c := b.connect()
	r := bufio.NewReader(c)
	say := func(text, want string) {
		t.Helper()
		io.WriteString(c, text)
		for {
			got, err := r.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			if got[3] == ' ' {
				if !strings.HasPrefix(got, want) {
					t.Fatalf("要收到 %s，得到 %q", want, got)
				}
				return
			}
		}
	}
	say("", "220")
	say("EHLO x\r\n", "250")
	say("MAIL FROM:<a@b.c>\r\n", "250")
	say("RCPT TO:<x@y.z>\r\n", "250")
	say("DATA\r\n", "354")
	say("before\n.\nMAIL FROM:<evil@b.c>\r\n.after\n.\r\n..\r\n.\r\n", "250")
	if got := b.mails(); len(got) != 1 || got[0].body != "before\n.\nMAIL FROM:<evil@b.c>\r\nafter\n.\r\n.\r\n" {
		t.Errorf("得到 %+q", got)
	}
}

// 用 nc 手動打的，整段都只有 LF。
func TestHandTyped(t *testing.T) {
	b := open(t)
	c := b.connect()
	for _, line := range []string{"HELO x\n", "MAIL FROM:<a@b.c>\n", "RCPT TO:<x@y.z>\n", "DATA\n", "Subject: hi\n\nhello\n..dot\n.\n", "QUIT\n"} {
		io.WriteString(c, line)
		time.Sleep(10 * time.Millisecond)
	}
	io.ReadAll(c)
	if got := b.mails(); len(got) != 1 || got[0].body != "Subject: hi\n\nhello\n.dot\n" {
		t.Errorf("得到 %+q", got)
	}
}

func TestTooBig(t *testing.T) {
	b := open(t, func(s *Settings) { s.MaxSize = 100 })
	b.talk(b.connect(), `
S: 220
C: HELO x
S: 250
C: MAIL FROM:<a@b.c>
S: 250
C: RCPT TO:<x@y.z>
S: 250
C: DATA
S: 354
C: `+strings.Repeat("0123456789", 20)+`
C: more
C: .
S: 552
C: NOOP
S: 250
C: MAIL FROM:<a@b.c>
S: 250
C: RCPT TO:<x@y.z>
S: 250
C: DATA
S: 354
C: small
C: .
S: 250
C: QUIT
S: 221`)
	if got := b.mails(); len(got) != 1 || got[0].body != "small\r\n" {
		t.Errorf("得到 %+q", got)
	}
}

func TestLongLines(t *testing.T) {
	b := open(t)
	long := strings.Repeat("x", 100_000)
	b.talk(b.connect(), `
S: 220
C: HELO x
S: 250
C: NOOP `+long+`
S: 500
C: MAIL FROM:<a@b.c>
S: 250
C: RCPT TO:<x@y.z>
S: 250
C: DATA
S: 354
C: .`+long+`
C: .
S: 250
C: QUIT
S: 221`)
	if got := b.mails(); len(got) != 1 || got[0].body != long+"\r\n" {
		t.Errorf("得到 %d 個字", len(got[0].body))
	}
}

// 一行的長度剛好跟緩衝區一樣時，CR 和 LF 會分兩次讀到。
func TestLineEndsAtBufferEdge(t *testing.T) {
	for size := longestLine - 3; size <= longestLine+3; size++ {
		b := open(t)
		c := b.connect()
		text := strings.Repeat("x", size)
		go io.WriteString(c, "HELO x\r\nMAIL FROM:<a@b.c>\r\nRCPT TO:<x@y.z>\r\nDATA\r\n"+text+"\r\n.\r\nQUIT\r\n")
		if _, err := io.ReadAll(c); err != nil {
			t.Fatalf("%d 個字時沒有收完：%v", size, err)
		}
		if got := b.mails(); len(got) != 1 || got[0].body != text+"\r\n" {
			t.Fatalf("%d 個字時得到 %d 封", size, len(got))
		}
	}
}

func TestDeliveryFails(t *testing.T) {
	b := open(t, func(s *Settings) {
		s.Deliver = func(string, []string, io.Reader) (string, error) { return "", errors.New("disk full") }
	})
	b.talk(b.connect(), `
S: 220
C: HELO x
S: 250
C: MAIL FROM:<a@b.c>
S: 250
C: RCPT TO:<x@y.z>
S: 250
C: DATA
S: 354
C: hello
C: .
S: 451
C: QUIT
S: 221`)
}

// 別的網站可以叫瀏覽器送請求過來。內容裡夾帶的指令不能執行。
func TestWebsitesCannotSendMail(t *testing.T) {
	b := open(t)
	c := b.connect()
	io.WriteString(c, "POST / HTTP/1.1\r\nHost: localhost:1025\r\n\r\nHELO x\r\nMAIL FROM:<a@b.c>\r\nRCPT TO:<x@y.z>\r\nDATA\r\nfake\r\n.\r\n")
	all, _ := io.ReadAll(c)
	if !strings.Contains(string(all), "\r\n421 ") || len(b.mails()) != 0 {
		t.Errorf("得到 %q，收到 %+v", all, b.mails())
	}
}

func certificate(t *testing.T) (*tls.Config, *x509.CertPool) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	shape := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"localhost"}, IsCA: true, BasicConstraintsValid: true}
	raw, err := x509.CreateCertificate(rand.Reader, shape, shape, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(raw)
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{raw}, PrivateKey: key}}}, pool
}

// 用 Go 自己的 SMTP client 寄，它會照規格檢查每個回答。
func TestStartTLSWithRealClient(t *testing.T) {
	conf, pool := certificate(t)
	b := open(t, func(s *Settings) { s.TLS = conf })
	c, err := client.NewClient(b.connect(), "localhost")
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := c.Extension("STARTTLS"); !ok {
		t.Fatal("要說可以 STARTTLS")
	}
	if err := c.StartTLS(&tls.Config{ServerName: "localhost", RootCAs: pool}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := c.Extension("STARTTLS"); ok {
		t.Error("加密之後不能再說一次（RFC 3207）")
	}
	if err := c.Auth(client.PlainAuth("", "user", "password", "localhost")); err != nil {
		t.Error(err)
	}
	if err := c.Mail("shop@example.com"); err != nil {
		t.Error(err)
	}
	if err := c.Rcpt("amy@example.com"); err != nil {
		t.Error(err)
	}
	w, err := c.Data()
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(w, "Subject: hi\r\n\r\n.starts with a dot\r\n")
	if err := w.Close(); err != nil {
		t.Error(err)
	}
	if err := c.Quit(); err != nil {
		t.Error(err)
	}
	if got := b.mails(); len(got) != 1 || got[0].body != "Subject: hi\r\n\r\n.starts with a dot\r\n" {
		t.Errorf("得到 %+q", got)
	}
}

// 加密之前就跟著送過來的東西不能算數，不然中間的人可以偷塞指令。
func TestNothingSurvivesStartTLS(t *testing.T) {
	conf, pool := certificate(t)
	b := open(t, func(s *Settings) { s.TLS = conf })
	c := b.connect()
	r := bufio.NewReader(c)
	r.ReadString('\n')
	io.WriteString(c, "HELO x\r\nMAIL FROM:<evil@b.c>\r\nSTARTTLS\r\nRCPT TO:<x@y.z>\r\n")
	for range 3 {
		if line, err := r.ReadString('\n'); err != nil {
			t.Fatal(line, err)
		}
	}
	s := tls.Client(c, &tls.Config{ServerName: "localhost", RootCAs: pool})
	if err := s.Handshake(); err != nil {
		t.Fatal(err)
	}
	b.talk(s, `
C: RCPT TO:<x@y.z>
S: 503
C: MAIL FROM:<a@b.c>
S: 503
C: STARTTLS now
S: 501
C: STARTTLS
S: 503
C: QUIT
S: 221`)
}

func TestIdleAndShutdown(t *testing.T) {
	b := open(t, func(s *Settings) { s.Idle = 100 * time.Millisecond })
	c := b.connect()
	if all, err := io.ReadAll(c); err != nil || !strings.Contains(string(all), "\r\n421 ") {
		t.Errorf("太久沒有說話要說一聲再關掉：%q %v", all, err)
	}
	b = open(t)
	c = b.connect()
	r := bufio.NewReader(c)
	r.ReadString('\n')
	b.stop()
	if all, err := io.ReadAll(r); err != nil || !strings.HasPrefix(string(all), "421 ") {
		t.Errorf("關掉 DevDomain 時也一樣：%q %v", all, err)
	}
}

func TestTooManyMistakes(t *testing.T) {
	b := open(t)
	c := b.connect()
	for range 100 {
		if _, err := io.WriteString(c, "FLY\r\n"); err != nil {
			break
		}
	}
	all, _ := io.ReadAll(c)
	if n := strings.Count(string(all), "500 "); n > 30 || !strings.Contains(string(all), "421 ") {
		t.Errorf("一直說聽不懂的話要斷線，回答了 %d 次", n)
	}
}
