package edge

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"devdomain/internal/config"
)

// authority 是測試用的根憑證。
type authority struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pool *x509.CertPool
}

func newAuthority(t testing.TB) *authority {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	shape := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "root"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	raw, err := x509.CreateCertificate(rand.Reader, shape, shape, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(raw)
	a := &authority{cert, key, x509.NewCertPool()}
	a.pool.AddCert(cert)
	return a
}

func (a *authority) issue(t testing.TB, until time.Time, names ...string) Cert {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	shape := &x509.Certificate{SerialNumber: big.NewInt(2), NotBefore: until.Add(-2 * time.Hour), NotAfter: until, DNSNames: names, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	raw, err := x509.CreateCertificate(rand.Reader, shape, a.cert, key.Public(), a.key)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := x509.MarshalECPrivateKey(key)
	return Cert{string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: raw})), string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: b}))}
}

func (c Cert) pair(t testing.TB) tls.Certificate {
	t.Helper()
	p, err := tls.X509KeyPair([]byte(c.Cert), []byte(c.Key))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// 收 TLS，解開之後轉給沒有加密的目標，例如 rediss:// 接到普通的 Redis。
func TestAcceptTLS(t *testing.T) {
	ca := newAuthority(t)
	k := open(t)
	k.plan.Certs = map[string]Cert{"cache.localhost": ca.issue(t, time.Now().Add(time.Hour), "cache.localhost")}
	at := k.add("a", func(f *config.Forward) { f.Options.TLS, f.Options.CertDomain = config.TLSOn, "cache.localhost" }, named(t, "redis"))
	c, err := tls.Dial("tcp", at, &tls.Config{ServerName: "cache.localhost", RootCAs: ca.pool})
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(c, "PING")
	c.CloseWrite() // TLS 也要能只關一個方向
	if b, err := io.ReadAll(c); err != nil || string(b) != "redis:PING" {
		t.Errorf("得到 %q %v", b, err)
	}
	c.Close()

	plain := dial(t, at) // 沒有加密的連進來，要說得出原因
	io.WriteString(plain, "PING\r\n")
	io.Copy(io.Discard, plain)
	k.until("說明原因", func() bool {
		for _, r := range k.detail("a").Recent {
			if r.Bad && strings.Contains(r.End, "TLS") {
				return true
			}
		}
		return false
	})
}

func TestCertProblems(t *testing.T) {
	ca := newAuthority(t)
	k := open(t)
	secure := func(f *config.Forward) { f.Options.TLS = config.TLSOn }
	at := k.add("a", secure, named(t, "x"))
	if d := k.detail("a"); d.State != Broken || !strings.Contains(d.Why, "憑證") {
		t.Errorf("還沒有憑證時不能開：%+v", d.Status)
	}
	k.plan.Certs = map[string]Cert{"": ca.issue(t, time.Now().Add(-time.Minute), "localhost")}
	k.apply()
	if d := k.detail("a"); d.State != Broken || !strings.Contains(d.Why, "過期") {
		t.Errorf("過期了要說：%+v", d.Status)
	}
	k.plan.Certs = map[string]Cert{"": ca.issue(t, time.Now().Add(time.Hour), "localhost")}
	k.apply()
	k.until("換成新的憑證", func() bool { return k.detail("a").State == Listening })
	if c, err := tls.Dial("tcp", at, &tls.Config{ServerName: "localhost", RootCAs: ca.pool}); err != nil {
		t.Error(err)
	} else {
		c.Close()
	}
}

// secureServer 是只收 TLS 的目標。
func secureServer(t *testing.T, cert Cert, serve func(half)) string {
	conf := &tls.Config{Certificates: []tls.Certificate{cert.pair(t)}}
	return server(t, func(c *net.TCPConn) {
		s := tls.Server(c, conf)
		if s.Handshake() == nil {
			serve(s)
			s.Close()
		}
	})
}

// 工具不會用 TLS，目標又只收 TLS 的時候，由這裡加密。
func TestConnectWithTLS(t *testing.T) {
	ca := newAuthority(t)
	cloud := secureServer(t, ca.issue(t, time.Now().Add(time.Hour), "db.example.com"), func(c half) {
		b, _ := io.ReadAll(c)
		io.WriteString(c, "cloud:"+string(b))
		c.CloseWrite()
	})
	k := open(t)
	at := k.add("a", func(f *config.Forward) { f.Options.TargetTLS = config.TLSOn }, cloud)
	if got := ask(t, at, "hi"); got != "cloud:hi" { // 這台電腦上的，自動時不檢查憑證
		t.Errorf("得到 %q", got)
	}
	k.edit("a", func(f *config.Forward) { f.Options.VerifyTarget = config.VerifyOn })
	c := dial(t, at)
	if n, err := c.Read(make([]byte, 1)); n > 0 || err == nil {
		t.Error("憑證不對要擋下來")
	}
	k.until("說明原因", func() bool {
		d := k.detail("a")
		return d.Targets[0].State == failed && strings.Contains(d.Targets[0].Why, "憑證") && strings.Contains(d.Recent[0].End, "憑證")
	})

	plain := k.add("b", func(f *config.Forward) { f.Options.TargetTLS = config.TLSOn }, server(t, func(c *net.TCPConn) { io.WriteString(c, "220 plain\r\n") }))
	dial(t, plain).Read(make([]byte, 1))
	k.until("目標不支援 TLS 時要說", func() bool { return strings.Contains(k.detail("b").Targets[0].Why, "不支援 TLS") })

	// 有些程式看不懂就直接斷線
	rude := k.add("c", func(f *config.Forward) { f.Options.TargetTLS = config.TLSOn }, server(t, func(c *net.TCPConn) { c.Read(make([]byte, 1<<10)) }))
	dial(t, rude).Read(make([]byte, 1))
	k.until("直接斷線的也要說", func() bool { return strings.Contains(k.detail("c").Targets[0].Why, "不支援 TLS") })
}

// PostgreSQL 的封包：長度、版本 3.0，後面是參數。
func startup(user string) []byte {
	body := append([]byte{0, 3, 0, 0}, []byte("user\x00"+user+"\x00\x00")...)
	return append(binary.BigEndian.AppendUint32(nil, uint32(len(body)+4)), body...)
}

func request(code uint32) []byte {
	return binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, 8), code)
}

// postgres 假裝是 PostgreSQL。cert 有值時收加密，回答收到的 user 是用什麼方式連的。
func postgres(t *testing.T, cert *Cert) string {
	return server(t, func(c *net.TCPConn) {
		var conn half = c
		how := "plain"
		for {
			head := make([]byte, 8)
			if _, err := io.ReadFull(conn, head); err != nil {
				return
			}
			if code := binary.BigEndian.Uint32(head[4:]); code == 80877103 {
				if cert == nil {
					io.WriteString(c, "N")
					continue
				}
				io.WriteString(c, "S")
				s := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{cert.pair(t)}})
				if s.Handshake() != nil {
					return
				}
				conn, how = s, "tls"
				continue
			}
			rest := make([]byte, binary.BigEndian.Uint32(head)-8)
			io.ReadFull(conn, rest)
			io.WriteString(conn, how+" "+strings.Split(string(rest), "\x00")[1])
			return
		}
	})
}

// PostgreSQL 要先問一句，對方說好才開始加密。
func TestPostgresTLS(t *testing.T) {
	ca := newAuthority(t)
	cert := ca.issue(t, time.Now().Add(time.Hour), "localhost")
	k := open(t)

	// 工具不加密，雲端的資料庫只收加密的
	out := k.add("out", func(f *config.Forward) { f.Options.TargetTLS = config.TLSPostgres }, postgres(t, &cert))
	c := dial(t, out)
	c.Write(startup("demo"))
	if b, _ := io.ReadAll(c); string(b) != "tls demo" {
		t.Errorf("得到 %q", b)
	}
	// psql 預設會先問能不能加密。要在這裡回答不行，不能送給目標
	c = dial(t, out)
	answer := make([]byte, 1)
	for _, code := range []uint32{80877104, 80877103} {
		c.Write(request(code))
		if _, err := io.ReadFull(c, answer); err != nil || answer[0] != 'N' {
			t.Fatalf("要回答 N，得到 %q %v", answer, err)
		}
	}
	c.Write(startup("demo"))
	if b, _ := io.ReadAll(c); string(b) != "tls demo" {
		t.Errorf("得到 %q", b)
	}

	// 反過來，工具要求加密，本機的資料庫不會
	k.plan.Certs = map[string]Cert{"": cert}
	in := k.add("in", func(f *config.Forward) { f.Options.TLS = config.TLSPostgres }, postgres(t, nil))
	conf := &tls.Config{ServerName: "localhost", RootCAs: ca.pool, NextProtos: []string{"postgresql"}}
	c = dial(t, in)
	c.Write(request(80877103))
	if _, err := io.ReadFull(c, answer); err != nil || answer[0] != 'S' {
		t.Fatalf("要回答 S，得到 %q %v", answer, err)
	}
	s := tls.Client(c, conf)
	s.Write(startup("demo"))
	if b, _ := io.ReadAll(s); string(b) != "plain demo" {
		t.Errorf("得到 %q", b)
	}
	// PostgreSQL 17 以後可以直接加密
	direct, err := tls.Dial("tcp", in, conf)
	if err != nil {
		t.Fatal(err)
	}
	defer direct.Close()
	direct.Write(startup("demo"))
	if b, _ := io.ReadAll(direct); string(b) != "plain demo" || direct.ConnectionState().NegotiatedProtocol != "postgresql" {
		t.Errorf("得到 %q %+v", b, direct.ConnectionState())
	}

	refuses := k.add("no", func(f *config.Forward) { f.Options.TargetTLS = config.TLSPostgres }, postgres(t, nil))
	c = dial(t, refuses)
	c.Write(startup("demo"))
	io.Copy(io.Discard, c)
	k.until("說目標不支援 TLS", func() bool { return strings.Contains(k.detail("no").Targets[0].Why, "不支援 TLS") })
}

// 用規格裡的例子比對，不是只讓自己寫的兩端互相對話。
func TestProxyHeaders(t *testing.T) {
	at := netip.MustParseAddrPort
	if got := string(proxyHeader(config.ProxyV1, at("192.168.0.1:56324"), at("192.168.0.11:443"))); got != "PROXY TCP4 192.168.0.1 192.168.0.11 56324 443\r\n" {
		t.Errorf("v1：得到 %q", got)
	}
	if got := string(proxyHeader(config.ProxyV1, at("[2001:db8::1]:1"), at("[::1]:65535"))); got != "PROXY TCP6 2001:db8::1 ::1 1 65535\r\n" {
		t.Errorf("v1 IPv6：得到 %q", got)
	}
	const sign = "0d0a0d0a000d0a515549540a"
	// 版本 2 加上 PROXY 是 21，TCP over IPv4 是 11，長度 12，再來是兩個位址和兩個 port
	if got := hex.EncodeToString(proxyHeader(config.ProxyV2, at("192.168.0.1:56324"), at("192.168.0.11:443"))); got != sign+"2111000c"+"c0a80001"+"c0a8000b"+"dc04"+"01bb" {
		t.Errorf("v2：得到 %s", got)
	}
	six := proxyHeader(config.ProxyV2, at("[2001:db8::1]:1"), at("[::1]:2"))
	if got := hex.EncodeToString(six[:16]); got != sign+"21210024" || len(six) != 16+36 || !bytes.Equal(six[len(six)-4:], []byte{0, 1, 0, 2}) {
		t.Errorf("v2 IPv6：得到 %x", six)
	}
	if got := string(proxyHeader(config.ProxyV1, at("[::ffff:10.0.0.1]:1"), at("[::ffff:10.0.0.2]:2"))); got != "PROXY TCP4 10.0.0.1 10.0.0.2 1 2\r\n" {
		t.Errorf("IPv4 包在 IPv6 裡面的：得到 %q", got)
	}
}

func TestProxyProtocolReachesTarget(t *testing.T) {
	k := open(t)
	echo := server(t, func(c *net.TCPConn) { io.Copy(c, c); c.CloseWrite() })
	at := k.add("a", func(f *config.Forward) { f.Options.ProxyProtocol = config.ProxyV1 }, echo)
	c := dial(t, at)
	io.WriteString(c, "hello")
	c.CloseWrite()
	b, _ := io.ReadAll(c)
	from, to := c.LocalAddr().(*net.TCPAddr), c.RemoteAddr().(*net.TCPAddr)
	want := string(proxyHeader(config.ProxyV1, from.AddrPort(), to.AddrPort())) + "hello"
	if string(b) != want {
		t.Errorf("目標收到 %q，要的是 %q", b, want)
	}
	if d := k.detail("a"); d.Recent[0].Sent != 5 {
		t.Errorf("自己加的開頭不能算進統計：%+v", d.Recent[0])
	}
}
