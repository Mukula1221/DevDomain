package engine

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/host/view"
	"devdomain/lang"
)

// mine 是使用者自己的憑證，用自己簽自己的代替。
func mine(t *testing.T, from, to time.Time, names ...string) (cert, key string) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	shape := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "My CA"}, NotBefore: from, NotAfter: to, DNSNames: names, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}}
	raw, err := x509.CreateCertificate(rand.Reader, shape, shape, k.Public(), k)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: raw})), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: secret}))
}

func TestAddCert(t *testing.T) {
	e := opened(t)
	now := time.Now()
	cert, key := mine(t, now.Add(-time.Hour), now.Add(30*24*time.Hour), "shop.test", "*.shop.test")
	other, otherKey := mine(t, now.Add(-time.Hour), now.Add(time.Hour), "x.test")
	expired, expiredKey := mine(t, now.Add(-2*time.Hour), now.Add(-time.Hour), "shop.test")
	locked := "-----BEGIN ENCRYPTED PRIVATE KEY-----\n" + key[strings.Index(key, "\n")+1:strings.LastIndex(key, "-----END")] + "-----END ENCRYPTED PRIVATE KEY-----\n"
	for want, x := range map[string][2]string{
		"找不到憑證": {"hello", key}, "找不到私鑰": {cert, ""}, "不是一對": {cert, otherKey}, "過期了": {expired, expiredKey}, "私鑰有密碼": {cert, locked},
		"憑證的內容讀不出來": {"-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n", key}, "私鑰的內容讀不出來": {cert, "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n"},
		"網站自己的要放第一張": {other + cert, key}, "太大": {cert + strings.Repeat("x", mostCert), key},
	} {
		_, err := e.AddCert([]byte(x[0]), []byte(x[1]))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("要說「%s」，得到 %v", want, err)
		}
		if err != nil && strings.Contains(err.Error(), strings.Split(key, "\n")[1]) {
			t.Error("錯誤訊息裡有私鑰")
		}
	}
	got, err := e.AddCert([]byte(cert+other+key), nil) // 貼在同一格也可以
	if err != nil || !slices.Equal(got.Names, []string{"shop.test", "*.shop.test", "127.0.0.1"}) || got.Issuer != "My CA" || got.NotAfter.Unix() != now.Add(30*24*time.Hour).Unix() {
		t.Fatalf("得到 %+v %v", got, err)
	}
	files := e.ownFiles(got.ID)
	for _, f := range []string{files.Cert, files.Key} {
		if info, err := os.Stat(f); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s 的權限不對 %v", f, err)
		}
	}
	if b, _ := os.ReadFile(files.Cert); strings.Contains(string(b), "PRIVATE") || strings.Count(string(b), "BEGIN CERT") != 2 {
		t.Errorf("憑證的檔案裡要有整串，不能有私鑰：%s", b)
	}

	site := func(id string, domains ...string) SiteInput {
		s := config.NewSite()
		s.Domains, s.Type, s.Body, s.Options.Cert = domains, config.TypeRespond, "x", id
		return SiteInput{Site: s}
	}
	if _, err := e.SaveSite(t.Context(), site(got.ID, "shop.test", "blog.test")); !strings.Contains(problemsIn(t, err)[0].Message, "沒有包含 blog.test") {
		t.Errorf("得到 %v", err)
	}
	if _, err := e.SaveSite(t.Context(), site(got.ID, "*.api.shop.test")); err == nil {
		t.Error("萬用網域要憑證裡也有才行")
	}
	for _, id := range []string{"nope", "../../caddy", "a/b"} {
		if _, err := e.SaveSite(t.Context(), site(id, "shop.test")); err == nil {
			t.Errorf("%s 不能用", id)
		}
	}
	s, err := e.SaveSite(t.Context(), site(got.ID, "shop.test", "*.shop.test"))
	if err != nil {
		t.Fatal(err)
	}
	c, _ := e.Store.Load()
	if text := e.Render(c).Text; !strings.Contains(text, "tls "+"`"+files.Cert+"` `"+files.Key+"`") && !strings.Contains(text, "tls "+files.Cert+" "+files.Key) {
		t.Errorf("Caddyfile 要用這張：%s", text)
	}

	// 匯出、變更紀錄和狀態裡都不能有私鑰，匯出檔連編號都沒有
	body := strings.Split(key, "\n")[1]
	shared, _ := json.Marshal(c.Shared())
	whole, _ := json.Marshal(c)
	state, _ := json.Marshal(e.OwnCerts(c))
	if strings.Contains(string(shared), got.ID) || strings.Contains(string(shared)+string(whole)+string(state)+e.Render(c).Text, body) {
		t.Error("私鑰或編號跑出去了")
	}
	back := c.Shared()
	back.Refill(c)
	if back.Sites[0].Options.Cert != got.ID {
		t.Error("匯入回同一台電腦時，要接著用原本的憑證")
	}

	// 檔案壞掉時，其他網域照樣能改，畫面會說明
	if err := os.WriteFile(files.Key, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if x := e.OwnCerts(c)[got.ID]; !x.Broken {
		t.Errorf("得到 %+v", x)
	}
	if text := e.Render(c).Text; strings.Contains(text, files.Key) {
		t.Error("讀不到的不能寫進 Caddyfile")
	}
	s.Name = "改別的"
	if _, err := e.SaveSite(t.Context(), SiteInput{Site: s}); err != nil {
		t.Errorf("得到 %v", err)
	}
}

func TestUnusedCertsAreDropped(t *testing.T) {
	e := opened(t)
	now := time.Now()
	add := func() string {
		cert, key := mine(t, now.Add(-time.Hour), now.Add(time.Hour), "shop.test")
		got, err := e.AddCert([]byte(cert), []byte(key))
		if err != nil {
			t.Fatal(err)
		}
		return got.ID
	}
	used, unused, fresh := add(), add(), add()
	s := config.NewSite()
	s.Domains, s.Type, s.Body, s.Options.Cert = []string{"shop.test"}, config.TypeRespond, "x", used
	saved, err := e.SaveSite(t.Context(), SiteInput{Site: s})
	if err != nil {
		t.Fatal(err)
	}
	saved.Options.Cert = "" // 不用了，但是變更紀錄還有，還原時要用
	if _, err := e.SaveSite(t.Context(), SiteInput{Site: saved}); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-25 * time.Hour)
	for _, id := range []string{used, unused} {
		os.Chtimes(e.ownFiles(id).Cert, old, old)
		os.Chtimes(e.ownFiles(id).Key, old, old)
	}
	add()
	exists := func(id string) bool { _, err := os.Stat(e.ownFiles(id).Key); return err == nil }
	if !exists(used) || exists(unused) || !exists(fresh) {
		t.Errorf("變更紀錄有的和剛存的留著：%v %v %v", exists(used), exists(unused), exists(fresh))
	}
}

// 這台電腦信任 DevDomain 的根憑證，能簽真的網站就能拿來冒充。
func TestIssueOnlyLocalNames(t *testing.T) {
	e, h, _ := hosted(t)
	h.addresses = []view.Address{{IP: "192.168.1.5"}}
	for _, name := range []string{"google.com", "localhost.evil.com", "x.internal.com", "x.nottest.com", "devdomain.localhost", "8.8.8.8", "192.168.1.6", "0.0.0.0", "::", "shop.test.", "a b", "*", "shop.test\nevil.com", "192.168.1.5.evil.com"} {
		got, names, err := e.IssueFor(t.Context(), []string{"shop.test", name}, "")
		if err != nil {
			continue
		}
		leaf := parsed(t, got.Cert)
		for _, n := range leaf.DNSNames {
			if !strings.HasSuffix(n, ".test") && !strings.HasSuffix(n, ".localhost") {
				t.Errorf("%q 簽出了 %v %v", name, names, leaf.DNSNames)
			}
		}
		if len(leaf.IPAddresses) > 0 || strings.Contains(name, "evil") {
			t.Errorf("%q 簽出了 %v %v", name, leaf.DNSNames, leaf.IPAddresses)
		}
	}
	got, names, err := e.IssueFor(t.Context(), []string{"DB.shop.test", "nas", "a.internal", "b.home.arpa", "*.shop.localhost", "localhost", "192.168.1.5", "127.0.0.1", "::1", " "}, "48h")
	if err != nil {
		t.Fatal(err)
	}
	leaf, root := parsed(t, got.Cert), rootOf(t, e)
	if strings.Join(names, " ") != "db.shop.test nas.localhost a.internal b.home.arpa *.shop.localhost localhost 192.168.1.5 127.0.0.1 ::1" || len(leaf.DNSNames) != 6 || len(leaf.IPAddresses) != 3 || leaf.IsCA {
		t.Errorf("得到 %v %v %v", names, leaf.DNSNames, leaf.IPAddresses)
	}
	if err := leaf.CheckSignatureFrom(root); err != nil || time.Until(leaf.NotAfter) > 48*time.Hour || time.Until(leaf.NotAfter) < 47*time.Hour {
		t.Errorf("得到 %v %v", leaf.NotAfter, err)
	}
	if _, _, _, err := pair(got.Cert, got.Key); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{"30m", "826d", "x"} {
		if ps := problemsIn(t, second(e.IssueFor(t.Context(), []string{"shop.test"}, bad))); ps[0].Field != "lifetime" {
			t.Errorf("%s 得到 %v", bad, ps)
		}
	}
	if ps := problemsIn(t, second(e.IssueFor(t.Context(), nil, ""))); ps[0].Field != "names" || ps.In(lang.Source) == "" {
		t.Errorf("得到 %v", ps)
	}
}

func second(_ Issued, _ []string, err error) error { return err }

func parsed(t *testing.T, b []byte) *x509.Certificate {
	t.Helper()
	block, _ := pem.Decode(b)
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func rootOf(t *testing.T, e *Engine) *x509.Certificate {
	t.Helper()
	b, err := e.RootCert()
	if err != nil {
		t.Fatal(err)
	}
	return parsed(t, b)
}
