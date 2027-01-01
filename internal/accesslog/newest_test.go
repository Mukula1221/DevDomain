package accesslog

import (
	"path/filepath"
	"strings"
	"testing"
)

func inOrder(list []Request) string { return uris(list) }

func TestNewestFirst(t *testing.T) {
	usual := counting
	counting = 0
	defer func() { counting = usual }()
	path := filepath.Join(t.TempDir(), "access.log")
	for i := range 4 { // 每個舊檔兩筆
		write(t, path, at(10*i+1, "/a"+string(rune('0'+i)))+at(10*i+2, "/b"+string(rune('0'+i))))
		roll(t, path, 10*i+3, i%2 == 0)
	}
	write(t, path, at(50, "/now"))

	page, err := Requests(path, here, "", Filter{}, 2)
	if got := inOrder(page.Entries); err != nil || got != "/b3 /now" || !page.More {
		t.Fatalf("得到 %q，還有更多 %v，%v", got, page.More, err)
	}
	if page.Matched >= 9 {
		t.Errorf("湊滿就要停，卻讀了 %d 筆", page.Matched)
	}
	write(t, path, at(51, "/next"))
	next, err := Requests(path, here, page.Next, Filter{}, 2)
	if got := inOrder(next.Entries); err != nil || got != "/next" || next.More {
		t.Errorf("接著讀得到 %q，還有更多 %v，%v", got, next.More, err)
	}

	all, err := Requests(path, here, "", Filter{}, 500)
	if got := inOrder(all.Entries); err != nil || got != "/a0 /b0 /a1 /b1 /a2 /b2 /a3 /b3 /now /next" || all.More || all.Matched != 10 {
		t.Errorf("全部得到 %q，還有更多 %v，共 %d 筆，%v", got, all.More, all.Matched, err)
	}

	if none, err := Requests(path, here, "", Filter{Search: "沒有這個"}, 2); err != nil || none.Entries == nil || len(none.Entries) != 0 || none.Next == "" {
		t.Errorf("找不到時要是空的清單，不是 null：%+v %v", none, err)
	}

	roll(t, path, 52, false)
	write(t, path, "") // 剛換檔，新的還沒有東西
	page, err = Requests(path, here, "", Filter{}, 2)
	if got := inOrder(page.Entries); err != nil || got != "/now /next" {
		t.Fatalf("剛換檔時得到 %q，%v", got, err)
	}
	write(t, path, at(60, "/later"))
	next, err = Requests(path, here, page.Next, Filter{}, 2)
	if got := inOrder(next.Entries); err != nil || got != "/later" {
		t.Errorf("剛換檔之後接著讀得到 %q，%v", got, err)
	}
}

func TestLatest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	write(t, path, at(1, "/shop?token=1")+at(2, "/blog"))
	roll(t, path, 3, true)
	write(t, path, at(4, "/shop?token=2"))
	got, err := Latest(path, here, 5, func(r *Request) bool {
		r.URI, _, _ = strings.Cut(r.URI, "?")
		return r.URI == "/shop"
	})
	if err != nil || inOrder(got) != "/shop /shop" || !got[0].Time.Before(got[1].Time) {
		t.Errorf("得到 %v，%v", got, err)
	}
	if got, err := Latest(filepath.Join(t.TempDir(), "access.log"), here, 5, func(*Request) bool { return true }); err != nil || len(got) != 0 {
		t.Errorf("還沒有記錄時得到 %v，%v", got, err)
	}
}
