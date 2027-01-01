package export

import (
	"bytes"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"iter"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/filter"
	"devdomain/internal/testkit/caddylog"
)

// taken 是記下的一筆。
type taken struct {
	filter.Detail
	asked, replied filter.Content
	said           []filter.Message
}

// box 是假的中間層，新的在前面。
type box []taken

func (b box) find(id string) (taken, bool) {
	i := slices.IndexFunc(b, func(x taken) bool { return x.UUID == id })
	if i < 0 {
		return taken{}, false
	}
	return b[i], true
}

func (b box) Oldest(time.Time) iter.Seq[filter.Summary] {
	return func(yield func(filter.Summary) bool) {
		for _, running := range []bool{false, true} {
			for _, x := range slices.Backward(b) {
				if x.Ended.IsZero() == running && !yield(x.Summary) {
					return
				}
			}
		}
	}
}

func (b box) Near(id string, _ time.Time) (filter.Summary, bool) {
	x, ok := b.find(id)
	return x.Summary, ok
}

func (b box) Detail(id string) (filter.Detail, bool) { x, ok := b.find(id); return x.Detail, ok }

func (b box) Content(id string, which filter.Side) (filter.Content, bool) {
	x, ok := b.find(id)
	if which == filter.Ask {
		return x.asked, ok
	}
	return x.replied, ok
}

func (b box) Messages(id string, _ int) ([]filter.Message, int) { x, _ := b.find(id); return x.said, 0 }

func header(name, value string, secret bool) filter.HeaderLine {
	return filter.HeaderLine{Name: name, Value: value, Secret: secret}
}

var began = time.Date(2026, 12, 29, 14, 3, 5, 0, time.UTC)

// capture 是花了 200 毫秒的一筆。
func capture(id, method, uri string, change func(*taken)) taken {
	x := taken{Detail: filter.Detail{Summary: filter.Summary{
		Request: accesslog.Request{Time: began.Add(200 * time.Millisecond), Millis: 200, Wait: 150, Host: "shop.localhost", Method: method, URI: uri, Status: 200, UUID: id, Proto: "HTTP/2.0", TLS: "tls1.3", Target: "localhost:5173"},
		Of:      "site:shop", Started: began, Ended: began.Add(200 * time.Millisecond),
	}}}
	if change != nil {
		change(&x)
	}
	return x
}

func logged(id, uri string, millis float64) string {
	return caddylog.Line(began.Add(200*time.Millisecond), "shop.localhost", uri, 200, millis, map[string]any{"dd_id": id, "dd_up": "/run/devdomain/filter.sock", "dd_at": "localhost:5173"})
}

type harFile struct {
	Log struct {
		Version string
		Entries []struct {
			StartedDateTime time.Time
			Time            float64
			Request         struct {
				Method, URL                   string
				Cookies, Headers, QueryString []pair
				PostData                      *struct{ MimeType, Text, Comment string }
			}
			Response struct {
				Status           int
				RedirectURL      string
				Cookies, Headers []pair
				Content          struct {
					Size                              int
					MimeType, Text, Encoding, Comment string
				}
			}
			Timings       struct{ Send, Wait, Receive float64 }
			By            string `json:"_by"`
			Target        string `json:"_target"`
			Error         string `json:"_error"`
			ResourceType  string `json:"_resourceType"`
			SocketMessage []struct {
				Type, Data string
				Opcode     int
			} `json:"_webSocketMessages"`
		}
	}
}

func (h harFile) urls() (out []string) {
	for _, e := range h.Log.Entries {
		out = append(out, strings.TrimPrefix(e.Request.URL, "https://shop.localhost"))
	}
	return out
}

func value(list []pair, name string) string {
	for _, p := range list {
		if p.Name == name {
			return p.Value
		}
	}
	return ""
}

// written 匯出成某一種格式。
func written(t *testing.T, name string, s Source, lines ...string) string {
	t.Helper()
	s.Path = filepath.Join(t.TempDir(), "access.log")
	caddylog.Append(t, s.Path, lines...)
	f, err := Find(Requests, name)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := Write(&b, f, s); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func readHAR(t *testing.T, text string) (h harFile) {
	t.Helper()
	if err := json.Unmarshal([]byte(text), &h); err != nil {
		t.Fatalf("%v：%s", err, text)
	}
	return h
}

// 有記下內容的帶全部的標頭和內容，沒有的照連線記錄寫。
func TestHARWithContent(t *testing.T) {
	login := capture("a", "POST", "/login?code=abc123&page=2", func(x *taken) {
		x.Status = 201
		x.RequestHeaders = []filter.HeaderLine{header("Authorization", "Bearer abcdef123456", true), header("Cookie", "sid=old-secret; theme=dark", true), header("Referer", "https://shop.localhost/?token=abcdef123456", false), header("X-Many", "1", false), header("X-Many", "2", false)}
		x.ResponseHeaders = []filter.HeaderLine{header("Location", "/next", false), header("Set-Cookie", "sid=new-secret; Path=/; HttpOnly", true)}
		x.asked = filter.Content{Data: []byte(`{"password":"hunter2"}`), Type: "application/json"}
		x.replied = filter.Content{Data: []byte(`{"access_token":"abcdef123456","name":"shop"}`), Type: "application/json", Cut: true}
	})
	logo := capture("b", "GET", "/logo", func(x *taken) {
		x.asked, x.replied = filter.Content{Data: []byte{0xff, 0xfe}, Type: "application/x-protobuf"}, filter.Content{Data: []byte{0x89, 'P', 'N', 'G'}, Type: "image/png"}
	})
	kept := box{logo, login}
	lines := []string{logged("a", "/login?code=abc123&page=2", 200), logged("b", "/logo", 200), logged("c", "/not-kept?token=abcdef123456", 200)}

	text := written(t, "har", Source{Raw: true, Kept: kept}, lines...)
	full := readHAR(t, text)
	if !slices.Equal(full.urls(), []string{"/login?code=abc123&page=2", "/logo", "/not-kept?token=abcdef123456"}) {
		t.Fatalf("得到 %v", full.urls())
	}
	first, second := full.Log.Entries[0], full.Log.Entries[1]
	if q := first.Request; !slices.Equal(q.Cookies, []pair{{"sid", "old-secret"}, {"theme", "dark"}}) || value(q.Headers, "Authorization") != "Bearer abcdef123456" || len(q.Headers) != 5 || q.PostData == nil || q.PostData.Text != `{"password":"hunter2"}` || q.PostData.MimeType != "application/json" {
		t.Errorf("請求得到 %+v", q)
	}
	if a := first.Response; a.RedirectURL != "/next" || len(a.Cookies) != 1 || a.Cookies[0].Value != "new-secret" || a.Content.Text != `{"access_token":"abcdef123456","name":"shop"}` || a.Content.Encoding != "" || a.Content.Size != 45 || a.Content.Comment != "truncated" {
		t.Errorf("回應得到 %+v", a)
	}
	if !first.StartedDateTime.Equal(began) || first.Time != 200 || first.Timings.Wait != 0 && first.Timings.Send+first.Timings.Wait+first.Timings.Receive != first.Time || first.Target != "localhost:5173" {
		t.Errorf("時間加起來要跟全部一樣：%+v", first)
	}
	if c := second.Response.Content; c.Encoding != "base64" || c.Text != "iVBORw==" || second.Request.PostData.Comment != "base64" || second.Request.PostData.Text != "//4=" {
		t.Errorf("不是文字的用 base64：%+v %+v", c, second.Request.PostData)
	}

	text = written(t, "har", Source{Kept: kept}, lines...)
	for _, leak := range []string{"old-secret", "new-secret", "abcdef123456", "hunter2", "abc123", "iVBORw", "//4="} {
		if strings.Contains(text, leak) {
			t.Errorf("沒有遮掉 %s：%s", leak, text)
		}
	}
	clean := readHAR(t, text).Log.Entries
	if e := clean[0]; !strings.Contains(e.Response.Content.Text, `"name":"shop"`) || !strings.Contains(e.Request.URL, "page=2") || value(e.Request.Headers, "Cookie") != "<redacted:secret>" || value(e.Request.Headers, "X-Many") != "1" || e.Request.Cookies == nil || len(e.Request.Cookies) != 0 {
		t.Errorf("其他的要留著，也看得出有 cookie：%+v", e)
	}
	if e := clean[1]; e.Response.Content.Comment != "not text, left out" || e.Response.Content.Text != "" || e.Response.Content.Size != 4 || e.Request.PostData.Text != "" {
		t.Errorf("看不出有沒有機敏資料的不能放：%+v", e)
	}
}

// 還在進行中和重送的，連線記錄裡沒有。條件一樣要照。
func TestHARHasWhatTheLogDoesNot(t *testing.T) {
	socket := capture("socket", "GET", "/hmr", func(x *taken) {
		x.Status, x.Started, x.Time, x.Ended, x.Millis = 101, time.Now().Add(-time.Minute), time.Now().Add(-time.Minute), time.Time{}, 0
		x.said = []filter.Message{{At: began, Sent: true, Kind: "text", Data: []byte("token=abcdef123456")}, {At: began, Kind: "binary", Data: []byte{1, 2}}, {At: began, Kind: "close"}}
	})
	again := capture("again", "GET", "/again", func(x *taken) { x.Replay, x.Target, x.By, x.Broken = true, "", "mock", filter.Broken })
	kept := box{socket, again, capture("other", "GET", "/other", func(x *taken) { x.Replay, x.Host = true, "blog.localhost" })}
	source := Source{Raw: true, Kept: kept, Filter: accesslog.Filter{Hosts: []string{"shop.localhost"}}}
	got := readHAR(t, written(t, "har", source, logged("x", "/logged", 5)))
	if !slices.Equal(got.urls(), []string{"/logged", "/again", "/hmr"}) {
		t.Fatalf("得到 %v", got.urls())
	}
	if e := got.Log.Entries[1]; e.By != "mock" || e.Error != "broken" || e.Target != "" {
		t.Errorf("得到 %+v", e)
	}
	e := got.Log.Entries[2]
	if e.Time < 59_000 || e.Time > 90_000 || time.Since(e.StartedDateTime) < 59*time.Second || e.ResourceType != "websocket" {
		t.Errorf("進行中的先算到現在：%+v", e)
	}
	if m := e.SocketMessage; len(m) != 3 || m[0].Type != "send" || m[0].Opcode != 1 || m[0].Data != "token=abcdef123456" || m[1].Type != "receive" || m[1].Data != base64.StdEncoding.EncodeToString([]byte{1, 2}) || m[2].Opcode != 8 {
		t.Errorf("得到 %+v", m)
	}
	source.Raw = false
	if m := readHAR(t, written(t, "har", source)).Log.Entries[1].SocketMessage; m[0].Data != "token=<redacted:secret>" || m[1].Data != "" {
		t.Errorf("訊息也要遮：%+v", m)
	}
	if table := written(t, "csv", source, logged("x", "/logged", 5)); strings.Count(table, "\r\n") != 3 || !strings.Contains(table, "/again") || strings.Contains(table, "/hmr") {
		t.Errorf("其他格式也要有重送的，但是寫不出還在進行中的：%q", table)
	}
}

// 連線記錄已經刪掉的那一段，用記下的補在最前面。同一個請求不能出現兩次。
func TestHARGoesBackFurtherThanTheLog(t *testing.T) {
	at := func(ago time.Duration) func(*taken) {
		return func(x *taken) { x.Started, x.Ended, x.Time = x.Started.Add(-ago), x.Ended.Add(-ago), x.Time.Add(-ago) }
	}
	kept := box{capture("a", "GET", "/a", at(20*time.Millisecond)), capture("old2", "GET", "/old2", at(time.Hour)), capture("old1", "GET", "/old1", at(2*time.Hour))}
	got := readHAR(t, written(t, "har", Source{Kept: kept}, logged("a", "/a", 200), logged("b", "/b", 200)))
	if !slices.Equal(got.urls(), []string{"/old1", "/old2", "/a", "/b"}) {
		t.Errorf("得到 %v", got.urls())
	}
	source := Source{Kept: kept, Filter: accesslog.Filter{Since: began.Add(-90 * time.Minute)}}
	if got := readHAR(t, written(t, "har", source, logged("b", "/b", 200))); !slices.Equal(got.urls(), []string{"/old2", "/b", "/a"}) {
		t.Errorf("得到 %v", got.urls())
	}
}

// 傳到一半斷線時 Caddy 來不及寫花多久和接到哪裡，有記下內容的就知道。
func TestCutRequestsAreFilledIn(t *testing.T) {
	kept := box{capture("a", "GET", "/events", func(x *taken) { x.Type, x.Branch = "text/event-stream", "fix-cart" })}
	cut := func(id string) string {
		return caddylog.Line(began.Add(200*time.Millisecond), "shop.localhost", "/events", 200, 0, map[string]any{"dd_id": id})
	}
	for id, want := range map[string]string{"": "0.0,0.0,,", "a": "200.0,150.0,localhost:5173,fix-cart"} {
		source := Source{Kept: kept}
		if id == "" {
			source.Kept = nil // 沒有記下內容
		}
		rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(written(t, "csv", source, cut(id)), bom))).ReadAll()
		if err != nil || len(rows) != 2 {
			t.Fatalf("得到 %q %v", rows, err)
		}
		got := map[string]string{}
		for i, name := range rows[0] {
			got[name] = rows[1][i]
		}
		if text := strings.Join([]string{got["duration_ms"], got["wait_ms"], got["target"], got["branch"]}, ","); text != want {
			t.Errorf("%q 得到 %s，要的是 %s", id, text, want)
		}
	}
	if e := readHAR(t, written(t, "har", Source{Kept: kept}, cut("a"))).Log.Entries[0]; e.Time != 200 || !e.StartedDateTime.Equal(began) || e.Target != "localhost:5173" {
		t.Errorf("得到 %+v", e)
	}
}
