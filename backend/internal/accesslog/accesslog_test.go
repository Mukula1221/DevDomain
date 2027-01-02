package accesslog

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

// pager 跟畫面一樣，接著上次的游標讀。
type pager struct {
	t      *testing.T
	path   string
	cursor string
}

func (p *pager) want(f Filter, limit, matched int, text string) {
	p.t.Helper()
	page, err := Requests(p.path, here, p.cursor, f, limit)
	if err != nil || uris(page.Entries) != text || page.Matched != matched {
		p.t.Errorf("得到 %q，符合 %d 筆，%v。要的是 %q，%d 筆", uris(page.Entries), page.Matched, err, text, matched)
	}
	p.cursor = page.Next
}

func TestReadsOnlyWhatIsNew(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	p := &pager{t: t, path: path}
	if p.want(Filter{}, 10, 0, ""); p.cursor != "" {
		t.Errorf("還沒有檔案，游標是 %q", p.cursor)
	}
	write(t, path, line("/0")+"壞掉的一行\n"+at(40, "/1"))
	page, err := Requests(path, here, "", Filter{}, 10)
	if err != nil || uris(page.Entries) != "/0 /1" {
		t.Fatalf("得到 %s, %v", uris(page.Entries), err)
	}
	if r := page.Entries[0]; r.Host != "shop.localhost" || r.Status != 200 || r.Millis != 12.5 || r.Time.UnixMilli() != 1798235039250 {
		t.Errorf("得到 %+v", r)
	}
	p.cursor = page.Next
	half := at(41, "/2")
	write(t, path, half[:20])
	if p.want(Filter{}, 10, 0, ""); p.cursor != page.Next {
		t.Errorf("還沒寫完的不能算，游標變成 %q", p.cursor)
	}
	write(t, path, half[20:])
	p.want(Filter{}, 10, 1, "/2")
	write(t, path, at(42, "/3"))
	roll(t, path, 43, true)
	write(t, path, at(44, "/4"))
	p.want(Filter{}, 10, 2, "/3 /4") // 換檔之前最後寫的也要看得到
	if err := Clear(path); err != nil {
		t.Fatal(err)
	}
	p.want(Filter{}, 10, 0, "")
	write(t, path, at(45, "/5"))
	p.want(Filter{}, 10, 1, "/5")
	p.cursor = "看不懂"
	p.want(Filter{}, 10, 1, "/5")
}

// 畫面只列最近的幾筆，但是要知道總共有幾筆，包含已經換下來的舊檔。
func TestCountsEverything(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	var old, now strings.Builder
	for i := range 10_000 {
		old.WriteString(at(i, fmt.Sprintf("/old/%d", i)))
		now.WriteString(at(20_000+i, fmt.Sprintf("/%d", i)))
	}
	write(t, path, old.String())
	roll(t, path, 10_001, true)
	write(t, path, now.String())
	p := &pager{t: t, path: path}
	p.want(Filter{}, 3, 20_000, "/9997 /9998 /9999")
	p.cursor = ""
	p.want(Filter{Search: "/old/999"}, 2, 11, "/old/9998 /old/9999")
	write(t, path, at(40_000, "/new")+at(40_001, "/old/new"))
	p.want(Filter{Search: "/old/"}, 2, 1, "/old/new")
}

func TestMessages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "caddy.log")
	write(t, path, `{"level":"info","ts":1798235038.25,"msg":"serving initial configuration"}`+"\n"+
		`{"level":"error","ts":1798235039.25,"logger":"tls.obtain","msg":"could not get certificate","identifier":"a.localhost","error":"boom"}`+"\n")
	all, err := Messages(path, "", Filter{}, 10)
	if err != nil || all.Matched != 2 || all.Entries[1].Level != "ERROR" || all.Entries[1].Text != "could not get certificate: a.localhost: boom" {
		t.Errorf("得到 %+v, %v", all, err)
	}
	for f, want := range map[*Filter]int{{Status: Problems}: 1, {Search: "INITIAL"}: 1, {Status: Problems, Search: "initial"}: 0, {Until: time.Unix(1798235039, 0)}: 1} {
		if got, err := Messages(path, "", *f, 10); err != nil || got.Matched != want {
			t.Errorf("%+v 得到 %+v, %v", *f, got, err)
		}
	}
}
