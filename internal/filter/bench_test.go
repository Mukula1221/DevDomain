package filter_test

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/filter"
	"devdomain/internal/testkit"
	"devdomain/lang"
)

// bench 只有中間層，前後都用假的，不用等 Caddy 啟動。網域的編號是 shop，正在記錄完整內容。
type bench struct {
	t   *testing.T
	e   *engine.Engine
	f   *filter.Filter
	url string
	n   atomic.Int64
}

func newBench(t *testing.T, inner http.HandlerFunc, change func(*config.Options)) *bench {
	t.Helper()
	t.Parallel()
	b := &bench{t: t, e: testkit.Open(t, nil)}
	b.f = filter.New(b.e)
	t.Cleanup(func() { b.f.Close() })
	l, err := net.Listen("unix", b.e.InnerSocket())
	if err != nil {
		t.Fatal(err)
	}
	both := new(http.Protocols)
	both.SetHTTP1(true)
	both.SetUnencryptedHTTP2(true)
	in := &http.Server{Handler: inner, Protocols: both}
	go in.Serve(l)
	t.Cleanup(func() { in.Close() })
	b.set(func(c *config.Config) {
		s := config.NewSite()
		s.ID, s.Domains, s.Targets = "shop", []string{"shop.localhost"}, []string{"5173"}
		if change != nil {
			change(&s.Options)
		}
		c.Sites = append(c.Sites, s)
	})
	if err := os.WriteFile(b.e.WatchFile(), []byte(`{"site:shop":{"until":"`+time.Now().Add(time.Hour).Format(time.RFC3339)+`"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	front := httptest.NewServer(b.f)
	t.Cleanup(front.Close)
	b.url = front.URL
	return b
}

// set 改設定檔，跟 devdomain 指令改的一樣。
func (b *bench) set(change func(*config.Config)) {
	b.t.Helper()
	c, err := b.e.Store.Load()
	if err != nil {
		b.t.Fatal(err)
	}
	change(&c)
	config.Normalize(&c)
	if ps := config.Validate(c, config.Ports{HTTP: 80, HTTPS: 443, UI: 8900}); len(ps) > 0 {
		b.t.Fatalf("測試資料本身不對：%v", ps)
	}
	if err := b.e.Store.Save(c, lang.T("模擬")); err != nil {
		b.t.Fatal(err)
	}
}

// unwatch 關掉「記錄完整內容」。
func (b *bench) unwatch() {
	b.t.Helper()
	if err := os.WriteFile(b.e.WatchFile(), []byte(`{}`), 0o600); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) options(change func(*config.Options)) {
	b.t.Helper()
	b.set(func(c *config.Config) { change(&c.Sites[0].Options) })
}

type answer struct {
	status int
	header http.Header
	body   string
	took   time.Duration
}

// ask 送一個請求。method 可以寫成「POST /path」。
func (b *bench) ask(what, body string, headers ...string) answer {
	b.t.Helper()
	a, err := b.try(what, body, headers...)
	if err != nil {
		b.t.Fatalf("%s：%v", what, err)
	}
	return a
}

func (b *bench) try(what, body string, headers ...string) (answer, error) {
	b.t.Helper()
	method, path, found := strings.Cut(what, " ")
	if !found {
		method, path = "GET", what
	}
	req, err := http.NewRequest(method, b.url+path, strings.NewReader(body))
	if err != nil {
		b.t.Fatal(err)
	}
	req.Host = "shop.localhost"
	req.Header.Set("X-DevDomain-Site", fmt.Sprintf("shop id-%d HTTP/2.0 tls1.3", b.n.Add(1)))
	req.Header.Set("X-Forwarded-For", "10.0.0.1")
	req.Header.Set("X-Forwarded-Proto", "https")
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	began := time.Now()
	res, err := (&http.Transport{DisableCompression: true, DisableKeepAlives: true}).RoundTrip(req)
	if err != nil {
		return answer{}, err
	}
	defer res.Body.Close()
	got, err := io.ReadAll(res.Body)
	return answer{res.StatusCode, res.Header, string(got), time.Since(began)}, err
}

// newest 是最新的一筆記錄。送完的時候可能還差一點才寫好。
// last 是這個網址最新的一筆，寫完才算。機器忙的時候，前一個請求可能比較晚寫完，newest 會拿到它。
func (b *bench) last(uri string) filter.Detail {
	b.t.Helper()
	for range 400 {
		for _, x := range b.f.List() {
			if x.URI == uri && !x.Ended.IsZero() {
				d, _ := b.f.Detail(x.UUID)
				return d
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	b.t.Fatalf("沒有記錄 %s", uri)
	return filter.Detail{}
}

func (b *bench) newest() filter.Detail {
	b.t.Helper()
	for range 200 {
		if list := b.f.List(); len(list) > 0 && !list[0].Ended.IsZero() {
			d, _ := b.f.Detail(list[0].UUID)
			return d
		}
		time.Sleep(5 * time.Millisecond)
	}
	b.t.Fatal("沒有記錄")
	return filter.Detail{}
}
