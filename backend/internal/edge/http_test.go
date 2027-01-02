package edge

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"devdomain/internal/config"
	"devdomain/lang"
)

func call(t *testing.T, base, method, path string, body, into any) (status int, text string) {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, base+path, bytes.NewReader(b))
	req.Header.Set("Accept-Language", "en")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	if into != nil {
		if err := json.Unmarshal(out, into); err != nil {
			t.Fatalf("%v：%s", err, out)
		}
	}
	return res.StatusCode, string(out)
}

func TestHandler(t *testing.T) {
	k := open(t)
	s := httptest.NewServer(k.e.Handler(func(r *http.Request) lang.Code { return lang.FromHeader(r.Header.Get("Accept-Language")) }))
	t.Cleanup(s.Close)
	f := config.NewForward()
	f.ID, f.Port, f.Targets = "a", portIn(k.add("x", nil, "localhost:1")), []string{named(t, "db")}
	plan := Plan{Forwards: []config.Forward{f}, Recent: 10, Grace: "1s"}

	var state State
	if status, text := call(t, s.URL, "PUT", "/edge", plan, &state); status != 200 || state.Forwards["a"].State != Listening {
		t.Fatalf("得到 %d %s", status, text)
	}
	var now Revision
	if call(t, s.URL, "GET", "/edge/revision", nil, &now); now.Revision != plan.Revision() || state.Revision != now.Revision {
		t.Errorf("送出去再算一次要一樣：%q %q", now.Revision, plan.Revision())
	}
	if got := ask(t, "127.0.0.1:"+strings.TrimPrefix(f.Address(), "localhost:"), "x"); got != "db:x" {
		t.Errorf("得到 %q", got)
	}
	var d Detail
	k.until("看得到連線", func() bool {
		call(t, s.URL, "GET", "/edge/forward/a", nil, &d)
		return len(d.Recent) == 1 && !d.Recent[0].Open
	})
	if strings.ContainsFunc(d.Recent[0].End, func(r rune) bool { return r > 0x3000 }) && d.Recent[0].End != "" {
		t.Logf("還沒翻譯：%s", d.Recent[0].End)
	}
	if status, _ := call(t, s.URL, "POST", "/edge/forward/a/check", nil, &d); status != 200 {
		t.Errorf("得到 %d", status)
	}
	for _, path := range []string{"/edge/forward/nope", "/edge/forward/x"} {
		if status, _ := call(t, s.URL, "GET", path, nil, nil); status != http.StatusNotFound {
			t.Errorf("%s 得到 %d", path, status)
		}
	}
	if status, _ := call(t, s.URL, "PUT", "/edge", "不是設定", nil); status != http.StatusBadRequest {
		t.Errorf("看不懂的內容得到 %d", status)
	}
}
