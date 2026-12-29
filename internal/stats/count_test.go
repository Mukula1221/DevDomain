package stats

import (
	"encoding/json"
	"math"
	"testing"

	"devdomain/internal/accesslog"
)

func TestQuantile(t *testing.T) {
	var c Count
	for ms := 1; ms <= 100; ms++ {
		c.add(accesslog.Request{Status: 200, Millis: float64(ms)})
	}
	for q, want := range map[float64]float64{0.5: 50, 0.95: 95, 0.99: 99} {
		got := c.Times.quantile(q)
		if got == nil || math.Abs(*got-want) > 1 {
			t.Errorf("1 到 100 毫秒各一次，%v 的位置是 %v，要的是 %v", q, got, want)
		}
	}
	if got := (Times{}).quantile(0.5); got != nil {
		t.Errorf("沒有資料時不能說是 %v", *got)
	}
	var slow Count
	slow.add(accesslog.Request{Status: 200, Millis: 5 * 60_000})
	if got := slow.Times.quantile(0.5); got == nil || *got != 60_000 {
		t.Errorf("超過最後一個區間的，至少是 1 分鐘：%v", got)
	}
}

func TestWhatCountsAsSpeed(t *testing.T) {
	var c Count
	for _, r := range []accesslog.Request{
		{Status: 200, Millis: 10, Size: 5, Received: 2}, {Status: 304, Millis: 10}, {Status: 404, Millis: 10}, {Status: 502, Millis: 10},
		{Status: 200, Millis: 0},                             // 傳到一半斷線，不知道花了多久
		{Status: 499, Millis: 900}, {Status: 0, Millis: 900}, // 瀏覽器先走了
		{Status: 101, Millis: 9e6}, {Status: 200, Millis: 9e6, Type: "text/event-stream"}, // 會一直開著
	} {
		c.add(r)
	}
	if c.Codes != [5]int64{4, 1, 1, 1, 2} || c.Out != 5 || c.In != 2 {
		t.Errorf("得到 %+v", c)
	}
	if n := c.Times.total(); n != 4 {
		t.Errorf("算進速度的有 %d 筆", n)
	}
	if c.total() != 9 || c.failed() != 4 {
		t.Errorf("全部 %d，出錯 %d", c.total(), c.failed())
	}
}

func TestTimesAsJSON(t *testing.T) {
	var c, back Count
	c.add(accesslog.Request{Status: 200, Millis: 12})
	c.add(accesslog.Request{Status: 200, Millis: 13})
	c.add(accesslog.Request{Status: 200, Millis: 99_999})
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &back); err != nil || back != c {
		t.Errorf("%s 讀回來是 %+v %v", b, back, err)
	}
	if err := json.Unmarshal([]byte(`{"times":[99,1,-1,1,3]}`), &back); err != nil || back.Times.total() != 0 {
		t.Errorf("看不懂的區間要跳過：%+v %v", back, err)
	}
}

func TestRoute(t *testing.T) {
	for _, c := range []struct{ method, uri, want string }{
		{"GET", "/", "/"},
		{"GET", "/api/orders/42?page=1", "/api/orders/{id}"},
		{"POST", "/api/orders/42/items/7", "POST /api/orders/{id}/items/{id}"},
		{"GET", "/users/13eb8fa6-109f-4fbc-9290-15d73ef6afc3/", "/users/{id}/"},
		{"GET", "/files/5F2b8c1d9e3a4b6c7d8e", "/files/{id}"},
		{"GET", "/deadbeefdeadbeef", "/deadbeefdeadbeef"}, // 沒有數字的可能是真的字
		{"GET", "/v2/beef42/a1b2c3", "/v2/beef42/a1b2c3"},
		{"GET", "/assets/index-BdX9s2.js", "/assets/index-BdX9s2.js"},
		{"GET", "?a=1", "/"},
		{"OPTIONS", "*", "OPTIONS *"},
	} {
		if got := route(c.method, c.uri); got != c.want {
			t.Errorf("%s %s 得到 %q，要的是 %q", c.method, c.uri, got, c.want)
		}
	}
	long := route("GET", "/%E6%B8%AC"+string(make([]byte, 9000)))
	if len(long) > maxRoute+len("…") {
		t.Errorf("太長的要截斷，得到 %d 個 byte", len(long))
	}
}
