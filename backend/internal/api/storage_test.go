package api

import (
	"net/url"
	"testing"
	"time"

	"devdomain/internal/storage"
)

func TestStorage(t *testing.T) {
	c := open(t, nil)
	id := c.add(plainSite("shop", "hello"))[0]
	c.want(c.send("POST", "/api/captures/watch", map[string]any{"of": []string{"site:" + id}, "on": true}), 200, nil)
	c.browse("GET", "shop.localhost", "/a", "")
	c.captured(1)
	used := func() map[string]storage.Item {
		t.Helper()
		var list []storage.Item
		c.want(c.send("GET", "/api/storage", nil), 200, &list)
		out := map[string]storage.Item{}
		for i, x := range list {
			if out[x.Kind] = x; i > 0 && x.Bytes > list[i-1].Bytes {
				t.Errorf("用最多的要在前面：%+v", list)
			}
		}
		return out
	}
	c.until("連線記錄寫好", func() bool { return used()[storage.Logs].Bytes > 0 })
	all := used()
	for _, kind := range []string{storage.Captures, storage.Logs, storage.Messages, storage.Events, storage.History, storage.Bench, storage.Stats} {
		x, ok := all[kind]
		if !ok || (x.Bytes > 0 && kind != storage.Messages && (x.Oldest.IsZero() || time.Since(x.Oldest) > time.Hour)) {
			t.Errorf("%s 得到 %+v", kind, x)
		}
	}
	if _, ok := all[storage.Servers]; ok {
		t.Error("沒有背景程式時，不列伺服器的 log")
	}

	var cut storage.Cut
	past := "?before=" + url.QueryEscape(time.Now().Add(-time.Hour).Format(time.RFC3339))
	for kind, x := range all {
		c.want(c.send("GET", "/api/storage/"+kind+past, nil), 200, &cut)
		if cut.Bytes != 0 || cut.Count > 0 {
			t.Errorf("一小時以前的 %s 得到 %+v", kind, cut)
		}
		if x.Bytes == 0 {
			continue
		}
		c.want(c.send("GET", "/api/storage/"+kind, nil), 200, &cut)
		if cut.Bytes == 0 {
			t.Errorf("全部的 %s 得到 %+v", kind, cut)
		}
		c.want(c.send("DELETE", "/api/storage/"+kind, nil), 200, nil)
	}
	now := used()
	for _, kind := range []string{storage.Captures, storage.Logs, storage.History} {
		if now[kind].Bytes >= all[kind].Bytes {
			t.Errorf("清掉之後 %s 還有 %+v", kind, now[kind])
		}
	}
	if got := c.domains(); len(got) != 1 {
		t.Errorf("目前的設定不能動到，剩 %v", got)
	}
	c.want(c.send("GET", "/api/storage/nope", nil), 404, nil)
	c.want(c.send("DELETE", "/api/storage/logs?before=yesterday", nil), 400, nil)
}
