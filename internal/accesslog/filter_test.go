package accesslog

import (
	"testing"
	"time"
)

func TestFilter(t *testing.T) {
	at := time.UnixMilli(1798235039250)
	r := Request{Time: at, Host: "api.shop.localhost", Method: "POST", URI: "/Cart?id=3", Status: 404, Target: "localhost:5000", Branch: "fix-cart", Agent: "curl/8.24"}
	for name, c := range map[string]struct {
		f    Filter
		want bool
	}{
		"全部":      {Filter{}, true},
		"這個網域":    {Filter{Hosts: []string{"blog.localhost", "*.shop.localhost"}}, true},
		"另外設了的":   {Filter{Hosts: []string{"*.shop.localhost", "!api.shop.localhost"}}, false},
		"別的網域":    {Filter{Hosts: []string{"shop.localhost"}}, false},
		"之後的":     {Filter{Since: at.Add(time.Second)}, false},
		"剛好":      {Filter{Since: at, Until: at.Add(time.Millisecond)}, true},
		"之前的":     {Filter{Until: at}, false},
		"4xx":     {Filter{Status: "4xx"}, true},
		"5xx":     {Filter{Status: "5xx"}, false},
		"有問題的":    {Filter{Status: Problems}, true},
		"剛好 404":  {Filter{Status: "404"}, true},
		"剛好 500":  {Filter{Status: "500"}, false},
		"搜尋不分大小寫": {Filter{Search: "post API.shop.localhost/cart"}, true},
		"搜尋目標和分支": {Filter{Search: "localhost:5000 fix"}, true},
		"搜尋瀏覽器":   {Filter{Search: "CURL"}, true},
		"搜尋不到":    {Filter{Search: "firefox"}, false},
		"都要符合才算":  {Filter{Status: "4xx", Search: "firefox"}, false},
		"方法":      {Filter{Method: "post"}, true},
		"別的方法":    {Filter{Method: "GET"}, false},
	} {
		if err := c.f.Check(); err != nil {
			t.Errorf("%s：%v", name, err)
		}
		if got := c.f.Match(r); got != c.want {
			t.Errorf("%s 得到 %v", name, got)
		}
	}
	for _, bad := range []string{"6xx", "abc", "4", "4XX", "-1", "1000"} {
		if (Filter{Status: bad}).Check() == nil {
			t.Errorf("%q 應該看不懂", bad)
		}
	}
	if (Filter{Status: "2xx"}).Match(Request{Status: 499}) || !(Filter{Status: Problems}).Match(Request{Status: 0}) {
		t.Error("中斷的算有問題，不算 2xx")
	}
}

func TestMoment(t *testing.T) {
	now := time.Date(2026, 12, 29, 14, 3, 5, 0, time.Local)
	for text, want := range map[string]time.Time{
		"1h": now.Add(-time.Hour), "7d": now.Add(-7 * 24 * time.Hour), "2026-12-28": time.Date(2026, 12, 28, 0, 0, 0, 0, time.Local), "2026-12-28 09:30": time.Date(2026, 12, 28, 9, 30, 0, 0, time.Local),
		"2026-12-28T01:02:03.456Z": time.Date(2026, 12, 28, 1, 2, 3, 456_000_000, time.UTC),
	} {
		if got, err := Moment(text, now); err != nil || !got.Equal(want) {
			t.Errorf("%q 得到 %v %v，要的是 %v", text, got, err, want)
		}
	}
	for _, bad := range []string{"", "昨天", "1", "2026-13-01"} {
		if _, err := Moment(bad, now); err == nil {
			t.Errorf("%q 應該看不懂", bad)
		}
	}
}
