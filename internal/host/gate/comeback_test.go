package gate

import (
	"net/http"
	"net/url"
	"testing"
)

// 對方把 http 轉到 https 時，換成本機的網址會一直轉回同一頁。
func TestComeBackToHTTPS(t *testing.T) {
	for _, c := range []struct{ remote, location, want string }{
		{"http://api.example.com", "https://api.example.com/a", "https://api.example.com/a"},
		{"http://api.example.com", "http://api.example.com/a", "/a"},
		{"https://api.example.com", "http://api.example.com/a", "/a"}, // 對方躲在負載平衡後面，自己以為是 http
		{"http://api.example.com", "/a", "/a"},
	} {
		remote, err := url.Parse(c.remote)
		if err != nil {
			t.Fatal(err)
		}
		h := http.Header{"Location": {c.location}}
		comeBack(h, remote)
		if got := h.Get("Location"); got != c.want {
			t.Errorf("%s 轉到 %s，得到 %q，要的是 %q", c.remote, c.location, got, c.want)
		}
	}
}
