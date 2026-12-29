package api

import (
	"archive/zip"
	"bytes"
	"crypto/tls"
	"io"
	"net/http"
	"strings"
	"testing"

	"devdomain/internal/config"
	"devdomain/internal/engine"
)

func TestDownloadCertificate(t *testing.T) {
	c := open(t, nil)
	w := c.send("POST", "/api/certs/issue", map[string]any{"names": []string{"db.shop.test", "127.0.0.1"}})
	c.want(w, http.StatusOK, nil)
	if h := w.Header(); h.Get("Content-Disposition") != `attachment; filename="db.shop.test.zip"` || h.Get("Cache-Control") != "no-store" {
		t.Errorf("得到 %v", h)
	}
	z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name], _ = io.ReadAll(r)
	}
	if _, err := tls.X509KeyPair(files["db.shop.test.crt"], files["db.shop.test.key"]); err != nil || len(files) != 3 || !bytes.Contains(files["devdomain-root.crt"], []byte("BEGIN CERTIFICATE")) {
		t.Errorf("得到 %d 個檔案 %v", len(files), err)
	}
	secret := strings.Split(string(files["db.shop.test.key"]), "\n")[1]
	for _, path := range []string{"/api/state", "/api/events?limit=50", "/api/export", "/api/history"} {
		text := c.send("GET", path, nil).Body.String()
		if strings.Contains(text, secret) {
			t.Errorf("%s 有私鑰", path)
		}
		if path == "/api/events?limit=50" && !strings.Contains(text, "簽了一張憑證：db.shop.test、127.0.0.1") {
			t.Errorf("事件是 %s", text)
		}
	}
	var e struct{ Problems config.Problems }
	c.want(c.send("POST", "/api/certs/issue", map[string]any{"names": []string{"google.com"}}), http.StatusUnprocessableEntity, &e)
	if len(e.Problems) != 1 || e.Problems[0].Field != "names" {
		t.Errorf("得到 %+v", e)
	}
}

func TestUseOwnCertificate(t *testing.T) {
	c := open(t, nil)
	got, _, err := c.s.Engine.IssueFor(t.Context(), []string{"shop.test"}, "48h")
	if err != nil {
		t.Fatal(err)
	}
	var added engine.OwnCert
	c.want(c.send("POST", "/api/certs", map[string]string{"cert": string(got.Cert), "key": string(got.Key)}), http.StatusOK, &added)
	s := site("shop.test")
	s.Options.Cert = added.ID
	c.want(c.send("POST", "/api/sites", siteBody{Site: s}), http.StatusOK, nil)
	var state struct{ Certs map[string]engine.OwnCert }
	w := c.send("GET", "/api/state", nil)
	c.want(w, http.StatusOK, &state)
	if x := state.Certs[added.ID]; x.Broken || len(x.Names) != 1 || x.Names[0] != "shop.test" || strings.Contains(w.Body.String(), "PRIVATE") {
		t.Errorf("得到 %+v", x)
	}
	var e struct{ Problems config.Problems }
	c.want(c.send("POST", "/api/certs", map[string]string{"cert": string(got.Cert), "key": "-----BEGIN PRIVATE KEY-----\nc2VjcmV0\n-----END PRIVATE KEY-----"}), http.StatusUnprocessableEntity, &e)
	if len(e.Problems) != 1 || e.Problems[0].Field != "options.cert" || strings.Contains(e.Problems[0].Message, "c2VjcmV0") {
		t.Errorf("得到 %+v", e)
	}
}
