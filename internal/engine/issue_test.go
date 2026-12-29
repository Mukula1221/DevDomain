package engine

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"devdomain/internal/config"
)

// withRoot 是有根憑證的 Engine，檔案的格式跟 Caddy 產生的一樣。
func rootless(t *testing.T) *Engine {
	t.Helper()
	e, err := Open(Options{DataDir: t.TempDir(), RunDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func withRoot(t *testing.T) *Engine {
	t.Helper()
	e := rootless(t)
	newRoot(t, e, time.Now().Add(10*365*24*time.Hour))
	return e
}

func newRoot(t *testing.T, e *Engine, until time.Time) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	shape := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "DevDomain Local CA - 2026 ECC Root"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: until, IsCA: true, BasicConstraintsValid: true, MaxPathLen: 1, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	raw, err := x509.CreateCertificate(rand.Reader, shape, shape, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := x509.MarshalECPrivateKey(key)
	if err := os.MkdirAll(filepath.Dir(e.Caddy.RootCert()), 0o700); err != nil {
		t.Fatal(err)
	}
	for file, block := range map[string]*pem.Block{e.Caddy.RootCert(): {Type: "CERTIFICATE", Bytes: raw}, filepath.Join(filepath.Dir(e.Caddy.RootCert()), "root.key"): {Type: "EC PRIVATE KEY", Bytes: b}} {
		if err := os.WriteFile(file, pem.EncodeToMemory(block), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func pool(t *testing.T, e *Engine) *x509.CertPool {
	t.Helper()
	b, err := e.RootCert()
	if err != nil {
		t.Fatal(err)
	}
	p := x509.NewCertPool()
	p.AppendCertsFromPEM(b)
	return p
}

func leaf(t *testing.T, x Issued) *x509.Certificate {
	t.Helper()
	pair, err := tls.X509KeyPair(x.Cert, x.Key)
	if err != nil {
		t.Fatal(err)
	}
	return pair.Leaf
}

// 信任根憑證的程式，要接受簽出來的憑證。
func TestIssue(t *testing.T) {
	e := withRoot(t)
	got, err := e.Issue([]string{"cache.localhost", "*.shop.localhost", "127.0.0.1", "::1"}, 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	c := leaf(t, got)
	for _, name := range []string{"cache.localhost", "api.shop.localhost", "127.0.0.1", "::1"} {
		if _, err := c.Verify(x509.VerifyOptions{DNSName: name, Roots: pool(t, e)}); err != nil {
			t.Errorf("%s：%v", name, err)
		}
	}
	if _, err := c.Verify(x509.VerifyOptions{DNSName: "bank.example.com", Roots: pool(t, e)}); err == nil {
		t.Error("沒有列的網域不能用")
	}
	if c.IsCA || !c.NotAfter.Equal(got.NotAfter) || time.Until(got.NotAfter) < 29*24*time.Hour || time.Until(got.NotAfter) > 31*24*time.Hour {
		t.Errorf("得到 %v %v", c.IsCA, got.NotAfter)
	}
	if c.NotBefore.After(time.Now().Add(-time.Minute)) {
		t.Error("兩台電腦的時間可能差一點，要從早一點開始算")
	}
}

func TestIssueBeforeCaddyIsReady(t *testing.T) {
	e := rootless(t)
	if _, err := e.Issue([]string{"localhost"}, time.Hour); !errors.Is(err, ErrNoCert) {
		t.Errorf("還沒有根憑證時得到 %v", err)
	}
}

func TestIssueNeverOutlivesRoot(t *testing.T) {
	e := withRoot(t)
	until := time.Now().Add(48 * time.Hour).Truncate(time.Second)
	newRoot(t, e, until)
	got, err := e.Issue([]string{"localhost"}, 30*24*time.Hour)
	if err != nil || got.NotAfter.After(until) {
		t.Errorf("得到 %v %v", got.NotAfter, err)
	}
	first, err := e.certFor("", config.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond) // 剩下的時間一直在變少，不能因為這樣就每次都重簽
	if again, err := e.certFor("", config.DefaultSettings()); err != nil || again != first {
		t.Errorf("還能用的要沿用：%v", err)
	}
}

// 每次都簽新的話，devdomain-host 會一直收到不一樣的設定。
func TestCertIsReusedUntilItIsTime(t *testing.T) {
	e := withRoot(t)
	s := config.DefaultSettings()
	first, err := e.certFor("cache.localhost", s)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := e.certFor("cache.localhost", s); err != nil || again != first {
		t.Errorf("還能用的要沿用：%v", err)
	}
	if other, err := e.certFor("", s); err != nil || other == first {
		t.Errorf("別的網域要用別張：%v", err)
	}
	for _, name := range []string{"cache.localhost", "localhost", "127.0.0.1", "::1"} {
		pair, _ := tls.X509KeyPair([]byte(first.Cert), []byte(first.Key))
		if err := pair.Leaf.VerifyHostname(name); err != nil {
			t.Error(err)
		}
	}

	s.IssuedLifetime = "10d" // 改了有效時間
	short, err := e.certFor("cache.localhost", s)
	if err != nil || short == first {
		t.Errorf("要照新的時間重簽：%v", err)
	}
	soon, err := e.Issue(namesOf("cache.localhost"), 10*24*time.Hour) // 只剩不到三分之一
	if err != nil {
		t.Fatal(err)
	}
	c := leaf(t, soon)
	root, _, err := e.root()
	if err != nil {
		t.Fatal(err)
	}
	if fits(c, root, namesOf("cache.localhost"), 10*24*time.Hour, c.NotAfter.Add(-3*24*time.Hour)) || !fits(c, root, namesOf("cache.localhost"), 10*24*time.Hour, time.Now()) {
		t.Error("剩不到三分之一就要換")
	}

	newRoot(t, e, time.Now().Add(365*24*time.Hour)) // 根憑證重新產生了
	fresh, err := e.certFor("cache.localhost", s)
	if err != nil || fresh == short {
		t.Errorf("不是現在的根憑證簽的要重簽：%v", err)
	}
}

func TestIssuedCertWorksOverTLS(t *testing.T) {
	e := withRoot(t)
	cert, err := e.certFor("", config.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair([]byte(cert.Cert), []byte(cert.Key))
	if err != nil {
		t.Fatal(err)
	}
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{pair}})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		if c, err := l.Accept(); err == nil {
			c.(*tls.Conn).Handshake()
			c.Close()
		}
	}()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	c, err := tls.Dial("tcp", net.JoinHostPort("127.0.0.1", port), &tls.Config{RootCAs: pool(t, e)}) // 用 IP 連也要認得
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}
