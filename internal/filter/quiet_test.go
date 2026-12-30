package filter_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/testkit"
)

// 壓力測試的請求經過中間層時，照網域的設定處理，但是不記下來，也不複製給另一個伺服器。
func TestBenchLeavesNothingBehind(t *testing.T) {
	var saw atomic.Value
	w := open(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		for name := range r.Header {
			if strings.HasPrefix(name, "X-Devdomain") {
				saw.Store(name)
			}
		}
	}))
	other := &copies{}
	srv := httptest.NewServer(other)
	defer srv.Close()
	shop := w.add("shop", func(s *config.Site) {
		s.Options.Mirror, s.Options.MirrorTarget = true, fmt.Sprintf("localhost:%d", testkit.PortOf(t, srv.URL))
		s.Options.Mocks = []config.Mock{{Path: "/mock", Status: 201, Body: "mock"}}
	})
	w.watch(shop)
	for path, want := range map[string]struct {
		target string
		code   int
	}{"/a": {w.target, 200}, "/mock": {"", 201}} {
		b, err := w.e.PrepareBench(t.Context(), engine.BenchInput{Host: "shop", Path: path, Clients: 2, Count: 5})
		if err != nil {
			t.Fatal(err)
		}
		r, err := b.Do(t.Context())
		if err != nil || r.Codes[want.code] != 5 || r.Target != want.target {
			t.Errorf("%s 得到 %+v %v", path, r, err)
		}
	}
	w.send(w.h2, "GET", "shop", "/usual", nil, "X-DevDomain-Quiet", "yes") // 別人自己加的不算
	w.logged("/usual")
	if list := w.f.List(); len(list) != 1 || list[0].URI != "/usual" {
		t.Errorf("記下了 %+v", list)
	}
	if got := other.list(); len(got) != 1 || !strings.Contains(got[0], "/usual") {
		t.Errorf("複製了 %q", got)
	}
	if name := saw.Load(); name != nil {
		t.Errorf("伺服器收到 %v", name)
	}
	if text, _ := os.ReadFile(w.e.AccessLog()); strings.Contains(string(text), "/mock") || strings.Contains(string(text), `"uri":"/a"`) {
		t.Errorf("寫進記錄了：%s", text)
	}
}
