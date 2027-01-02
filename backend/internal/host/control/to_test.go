package control

import "testing"

func TestTo(t *testing.T) {
	for _, to := range []To{{Port: 5173}, {Project: "ab12cd34", Server: "."}, {Project: "ab12cd34", Server: "src/我的 web"}, {Project: "ab12cd34", Server: "api", Rule: true}, {Folder: `C:\work\我的 文件`}, {Folder: "/home/me/docs", SPA: true}, {Folder: "/", SPA: true, Browse: true}, {Folder: "/a", Browse: true}} {
		if got, ok := ParseTo(to.String()); !ok || got != to {
			t.Errorf("%q 讀回來是 %+v", to, got)
		}
	}
	for _, text := range []string{"", "port", "port/0", "port/70000", "port/x", "project/", "project//web", "project/ab12cd34", "rule/", "folder/", "folder//", "folder/x/%2Fa", "http://example.com"} {
		if got, ok := ParseTo(text); ok {
			t.Errorf("%q 應該看不懂，得到 %+v", text, got)
		}
	}
}
