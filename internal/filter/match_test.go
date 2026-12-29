package filter

import (
	"net/url"
	"testing"
)

func TestPattern(t *testing.T) {
	for _, c := range []struct {
		pattern, path string
		want          bool
	}{
		{"/api/products", "/api/products", true},
		{"/api/products", "/api/products?page=2", true}, // 沒寫 ? 就不看參數
		{"/api/products", "/api/products/1", false},
		{"/api/products", "/API/products", false},
		{"/api/products?page=2", "/api/products?page=2", true},
		{"/api/products?page=2", "/api/products?page=3", false},
		{"/api/products?page=2", "/api/products", false},
		{"/api/products?*", "/api/products?a=1", true},
		{"/api/users/*", "/api/users/1/orders", true},
		{"/api/users/*", "/api/users", false},
		{"/api/*/orders", "/api/1/orders", true},
		{"/api/*/orders", "/api/1/orders/2", false},
		{"/a*b*c", "/aXbYbZc", true},
		{"/a*b*c", "/aXcYb", false},
		{"/a*a", "/a", false}, // 兩個 a 不能是同一個
		{"*.js", "/assets/app.js", true},
		{"*", "/", true},
		{"/中文", "/%E4%B8%AD%E6%96%87", true},
		{"/%E4%B8%AD%E6%96%87", "/%E4%B8%AD%E6%96%87", true},
		{"/a%", "/a%25", true},
	} {
		u, err := url.Parse(c.path)
		if err != nil {
			t.Fatal(err)
		}
		if got := newPattern(c.pattern).match(u); got != c.want {
			t.Errorf("%s 對 %s 得到 %v", c.pattern, c.path, got)
		}
	}
}

// 「只對哪些路徑」跟路徑規則一樣，/api 包含底下的。
func TestPaths(t *testing.T) {
	for _, c := range []struct {
		list []string
		path string
		want bool
	}{
		{nil, "/any", true},
		{[]string{"/api"}, "/api", true},
		{[]string{"/api"}, "/api/users?x=1", true},
		{[]string{"/api"}, "/apis", false},
		{[]string{"/api/"}, "/api/users", true},
		{[]string{"/img", "*.js"}, "/a/b.js", true},
		{[]string{"/img", "*.js"}, "/a/b.css", false},
		{[]string{"/"}, "/a", true},
	} {
		u, _ := url.Parse(c.path)
		if got := newPaths(c.list).match(u); got != c.want {
			t.Errorf("%v 對 %s 得到 %v", c.list, c.path, got)
		}
	}
}
