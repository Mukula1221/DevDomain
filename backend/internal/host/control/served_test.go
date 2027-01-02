package control

import "testing"

func TestServed(t *testing.T) {
	for text, want := range map[string]Served{
		"localhost:53211":                   {Target: "localhost:53211"},
		"localhost:53211; branch=fix-cart":  {Target: "localhost:53211", Branch: "fix-cart"},
		"localhost:80; branch=%E6%B8%AC-1":  {Target: "localhost:80", Branch: "測-1"},
		"test.example.com:443":              {Target: "test.example.com:443"},
		"[2001:db8::1]:8080; branch=a.b_~c": {Target: "[2001:db8::1]:8080", Branch: "a.b_~c"},
		"devdomain":                         {},
		"mock":                              {By: ByMock},
		"cache":                             {By: ByCache},
		"limit":                             {By: ByLimit},
		"network":                           {By: ByNetwork},
	} {
		if got, ok := ParseServed(text); !ok || got != want {
			t.Errorf("%q 讀到 %+v %v，要的是 %+v", text, got, ok, want)
		}
		if got := want.String(); got != text {
			t.Errorf("%+v 寫成 %q，要的是 %q", want, got, text)
		}
	}
}

// 伺服器自己也可能送同名的標頭，內容什麼都有可能，不能照著顯示。
func TestServedIgnoresOthers(t *testing.T) {
	for _, text := range []string{
		"", "yes", "localhost", "localhost:", "localhost:0", "localhost:70000", "localhost:abc", "localhost:123456", ":3000",
		"localhost:3000 ", "localhost:3000; branch=", "localhost:3000; branch=a b", "localhost:3000; branch=%ZZ", "localhost:3000; branch=<script>",
		"mocks", "Mock", "mock; branch=a", "<b>:80", "http://localhost:3000", "localhost:3000; branch=a; branch=b", "localhost:3000, localhost:4000", "/run/devdomain/inner.sock", "a:b:80",
	} {
		if got, ok := ParseServed(text); ok {
			t.Errorf("%q 應該看不懂，得到 %+v", text, got)
		}
	}
}
