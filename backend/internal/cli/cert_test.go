package cli

import (
	"crypto/tls"
	"strings"
	"testing"
)

func TestCertForPrograms(t *testing.T) {
	s := open(t, nil)
	out := s.ok("cert", "new", "db.shop.test", "127.0.0.1", "--for", "48h")
	if _, err := tls.X509KeyPair([]byte(out), []byte(out)); err != nil {
		t.Errorf("存成一個檔案就要能用：%v", err)
	}
	s.fails(2, "請指定名稱", "cert", "new")
	s.fails(1, "無法簽發 google.com", "cert", "new", "google.com")
	contains(t, s.ok("events"), "簽發憑證：db.shop.test、127.0.0.1")

	s.ok("add", "db.shop.test", "type=respond", "body=hi")
	if code, o, e := s.run(out, "cert", "use", "db.shop.test"); code != 0 || !strings.Contains(o, "已改用自訂憑證") {
		t.Fatalf("得到 %d %s%s", code, o, e)
	}
	if s.site("db.shop.test").Options.Cert == "" {
		t.Error("沒有存")
	}
	if shown := s.ok("edit", "db.shop.test"); strings.Contains(shown, "\ncert ") {
		t.Error("編號是內部用的，不用列出來")
	}
	contains(t, s.ok("cert", "use", "db.shop.test", "off"), "已改用 DevDomain 簽發的憑證")
	if code, _, e := s.run("hello", "cert", "use", "db.shop.test"); code != 1 || !strings.Contains(e, "找不到憑證") {
		t.Errorf("得到 %d %s", code, e)
	}
	s.fails(2, "用法", "cert", "use")
	contains(t, s.ok("cert", "--info"), "到期日")
}
