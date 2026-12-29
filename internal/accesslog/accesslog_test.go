package accesslog

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func line(uri string) string {
	return fmt.Sprintf(`{"level":"info","ts":1798235039.25,"logger":"http.log.access.log0","msg":"handled request","request":{"method":"GET","host":"shop.localhost:8443","uri":%q},"duration":0.0125,"size":12,"status":200}`+"\n", uri)
}

func write(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func uris(rs []Request) string {
	var s []string
	for _, r := range rs {
		s = append(s, r.URI)
	}
	return strings.Join(s, " ")
}

func TestReadsOnlyWhatIsNew(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	if rs, cur, err := Requests(path, here, "", 10); err != nil || len(rs) != 0 || cur != "" {
		t.Fatalf("還沒有檔案：%v %q %v", rs, cur, err)
	}
	write(t, path, line("/1")+"壞掉的一行\n"+line("/2"))
	rs, cur, err := Requests(path, here, "", 10)
	if err != nil || uris(rs) != "/1 /2" {
		t.Fatalf("得到 %s, %v", uris(rs), err)
	}
	if r := rs[0]; r.Host != "shop.localhost" || r.Status != 200 || r.Millis != 12.5 || r.Time.UnixMilli() != 1798235039250 {
		t.Errorf("得到 %+v", r)
	}
	half := line("/3")
	write(t, path, half[:20])
	if rs, next, _ := Requests(path, here, cur, 10); len(rs) != 0 || next != cur {
		t.Errorf("還沒寫完的不能算：%s", uris(rs))
	}
	write(t, path, half[20:])
	rs, cur, _ = Requests(path, here, cur, 10)
	if uris(rs) != "/3" {
		t.Errorf("得到 %s", uris(rs))
	}

	if err := os.Rename(path, path+".1"); err != nil { // Caddy 把記錄檔換新
		t.Fatal(err)
	}
	write(t, path, line("/4"))
	rs, cur, _ = Requests(path, here, cur, 10)
	if uris(rs) != "/4" {
		t.Errorf("換檔之後得到 %s", uris(rs))
	}
	if err := Clear(path); err != nil {
		t.Fatal(err)
	}
	write(t, path, line("/55"))
	if rs, _, _ = Requests(path, here, cur, 10); uris(rs) != "/55" {
		t.Errorf("清空之後得到 %s", uris(rs))
	}
}

func TestLimitAndHugeFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	var b strings.Builder
	for i := range 20000 {
		b.WriteString(line(fmt.Sprintf("/%d", i)))
	}
	write(t, path, b.String())
	rs, _, err := Requests(path, here, "", 3)
	if err != nil || uris(rs) != "/19997 /19998 /19999" {
		t.Errorf("得到 %s, %v", uris(rs), err)
	}
}

func TestMessages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "caddy.log")
	write(t, path, `{"level":"error","ts":1798235039.25,"logger":"tls.obtain","msg":"could not get certificate","identifier":"a.localhost","error":"boom"}`+"\n")
	ms, _, err := Messages(path, "", 10)
	if err != nil || len(ms) != 1 || ms[0].Level != "ERROR" || ms[0].Text != "could not get certificate: a.localhost: boom" {
		t.Errorf("得到 %+v, %v", ms, err)
	}
}
