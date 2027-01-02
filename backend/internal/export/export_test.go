package export

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/events"
	"devdomain/internal/stats"
	"devdomain/internal/testkit/caddylog"
	"devdomain/lang"
)

// apache 是 Apache 文件裡的例子：frank 在 2000/10/10 打開一張圖。
var apache = accesslog.Request{
	IP: "127.0.0.1", User: "frank", Method: "GET", URI: "/apache_pb.gif", Proto: "HTTP/1.0", Status: 200, Size: 2326, Host: "www.example.com",
	Time: time.Date(2000, 10, 10, 13, 55, 36, 0, time.FixedZone("", -7*3600)), Referer: "http://www.example.com/start.html", Agent: "Mozilla/4.08 [en] (Win98; I ;Nav)",
}

// one 只寫一筆，不經過檔案。
func one(t *testing.T, make func(w *bytes.Buffer) encoder, r accesslog.Request) string {
	t.Helper()
	var b bytes.Buffer
	e := make(&b)
	if err := errors.Join(e.begin(), e.add(r), e.end()); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func inZone(kind string) func(w *bytes.Buffer) encoder {
	return func(w *bytes.Buffer) encoder { return ncsa{w, kind, time.FixedZone("", -7*3600)} }
}

func TestNCSA(t *testing.T) {
	common := `127.0.0.1 - frank [10/Oct/2000:13:55:36 -0700] "GET /apache_pb.gif HTTP/1.0" 200 2326`
	combined := common + ` "http://www.example.com/start.html" "Mozilla/4.08 [en] (Win98; I ;Nav)"`
	for kind, want := range map[string]string{"common": common, "combined": combined, "vcombined": "www.example.com:443 " + combined} {
		if got := one(t, inZone(kind), apache); got != want+"\n" {
			t.Errorf("%s 得到\n%s要的是\n%s", kind, got, want)
		}
	}
	odd := accesslog.Request{
		Time: apache.Time.Add(1500 * time.Millisecond), Millis: 1500, Method: "GET", URI: "/a\"b\\c\x01測", Proto: "HTTP/2.0", Host: "shop.localhost", Port: 8443, User: "a b", Agent: "\"x\"\n\t",
	}
	// 時間是收到請求的時間。沒有內容、沒有值寫 -。還沒回應就斷線的寫 499
	want := `shop.localhost:8443 - - a%20b [10/Oct/2000:13:55:36 -0700] "GET /a\"b\\c\x01\xe6\xb8\xac HTTP/2.0" 499 - "-" "\"x\"\n\t"` + "\n"
	if got := one(t, inZone("vcombined"), odd); got != want {
		t.Errorf("得到\n%s要的是\n%s", got, want)
	}
}

func TestW3C(t *testing.T) {
	r := accesslog.Request{
		Time: time.Date(2026, 12, 29, 14, 3, 5, 0, time.FixedZone("", 8*3600)), Millis: 182.6, Wait: 170, Method: "GET", URI: "/api/orders/42?page=1&q=a b", Status: 200, Size: 12600, Received: 5, Host: "api.shop.localhost",
		IP: "10.88.0.1", Agent: "Mozilla/5.0 (Windows NT 10.0)", Proto: "HTTP/2.0", TLS: "tls1.3", Target: "localhost:53211", UUID: "x",
	}
	var b bytes.Buffer
	e := w3c{&b, "0.17.0", time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)}
	if err := errors.Join(e.begin(), e.add(r)); err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
	if got[0] != "#Software: DevDomain 0.17.0" || got[1] != "#Version: 1.0" || got[2] != "#Date: 2026-12-29 08:00:00" || !strings.HasPrefix(got[3], "#Fields: ") {
		t.Errorf("開頭要有 #Version 和 #Fields：%q", got[:4])
	}
	values := map[string]string{}
	names, fields := strings.Fields(strings.TrimPrefix(got[3], "#Fields: ")), strings.Split(got[4], " ")
	if len(names) != len(fields) {
		t.Fatalf("有 %d 個欄位名稱，%d 個值", len(names), len(fields))
	}
	for i, name := range names {
		values[name] = fields[i]
	}
	for name, want := range map[string]string{
		"date": "2026-12-29", "time": "06:03:05", // 一律 UTC
		"s-ip": "-", "cs-method": "GET", "cs-uri-stem": "/api/orders/42", "cs-uri-query": "page=1&q=a+b", "s-port": "443", "cs-username": "-", "c-ip": "10.88.0.1",
		"cs(User-Agent)": "Mozilla/5.0+(Windows+NT+10.0)", "cs(Referer)": "-", "sc-status": "200", "time-taken": "183",
	} {
		if values[name] != want {
			t.Errorf("%s 是 %q，要的是 %q", name, values[name], want)
		}
	}
	// 跟 IIS 預設的一樣，不能多也不能少
	if iis := "date time s-ip cs-method cs-uri-stem cs-uri-query s-port cs-username c-ip cs(User-Agent) cs(Referer) sc-status sc-substatus sc-win32-status time-taken"; strings.Join(names, " ") != iis {
		t.Errorf("欄位是 %v", names)
	}
}

func TestCSV(t *testing.T) {
	r := apache
	r.Agent, r.Referer, r.Target = "=HYPERLINK(\"http://evil\")", "a,\"b\"\nc", "+1"
	raw := one(t, func(w *bytes.Buffer) encoder { return &requests{w: w, format: csvFile} }, r)
	if !strings.HasPrefix(raw, "\xEF\xBB\xBFtime,host,method,url,") || strings.Count(raw, "\r\n") != 3 { // 欄位名稱、內容裡的換行、內容
		t.Errorf("要有 BOM，用 CRLF 換行：%q", raw)
	}
	if !strings.Contains(raw, `"a,""b""`) { // RFC 4180 第 7 條：引號寫兩次
		t.Errorf("逗號和引號要包起來：%s", raw)
	}
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(raw, "\ufeff"))).ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatalf("%v %v", rows, err)
	}
	got := map[string]string{}
	for i, name := range rows[0] {
		got[name] = rows[1][i]
	}
	for name, want := range map[string]string{
		"time": r.Time.Local().Format("2006-01-02 15:04:05.000"), "url": "https://www.example.com/apache_pb.gif", "status": "200", "sent_bytes": "2326", "user": "frank",
		"user_agent": `'=HYPERLINK("http://evil")`, "target": "'+1", // Excel 會當成公式的
	} {
		if got[name] != want {
			t.Errorf("%s 是 %q，要的是 %q", name, got[name], want)
		}
	}
	for in, want := range map[string]string{"": "", "a=1": "a=1", "-1": "'-1", "@x": "'@x", "\tx": "'\tx", "＝1": "'＝1"} {
		if got := text(in); got != want {
			t.Errorf("%q 得到 %q", in, got)
		}
	}
}

// sample 是有全部欄位的一筆。
func sample() accesslog.Request {
	return accesslog.Request{
		Time: time.UnixMilli(1798524185200), Millis: 200, Wait: 150, Host: "api.shop.localhost", Port: 8443, Method: "POST", URI: "/api/cart?id=3&q=a%20b&flag", Status: 500, Size: 12600, Received: 7,
		UUID: "13eb8fa6-109f-4fbc-9290-15d73ef6afc3", Target: "localhost:53211", Branch: "fix-cart", Proto: "HTTP/2.0", TLS: "tls1.3", IP: "10.88.0.1", User: "dev", Agent: "curl/8.24.0", Referer: "https://shop.localhost/", Type: "application/json", Error: "壞了",
	}
}

func decode(t *testing.T, text string) (out map[string]any) {
	t.Helper()
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%v：%s", err, text)
	}
	return out
}

// at 用 a.b.0 這種寫法找裡面的值。
func at(t *testing.T, v any, path string) any {
	t.Helper()
	for key := range strings.SplitSeq(path, "/") {
		switch x := v.(type) {
		case map[string]any:
			v = x[key]
		case []any:
			var i int
			if _, err := fmt.Sscan(key, &i); err != nil || i >= len(x) {
				return nil
			}
			v = x[i]
		default:
			return nil
		}
	}
	return v
}

func wantAt(t *testing.T, v any, want map[string]any) {
	t.Helper()
	for path, value := range want {
		if got := at(t, v, path); fmt.Sprintf("%T %v", got, got) != fmt.Sprintf("%T %v", value, value) {
			t.Errorf("%s 是 %T %v，要的是 %T %v", path, got, got, value, value)
		}
	}
}

func TestJSONLines(t *testing.T) {
	raw := one(t, func(w *bytes.Buffer) encoder { return lines{newJSON(w)} }, sample())
	if strings.Count(raw, "\n") != 1 || strings.Contains(raw, `\u0026`) {
		t.Errorf("一筆一行，網址裡的 & 照原樣：%s", raw)
	}
	var back accesslog.Request
	if err := json.Unmarshal([]byte(raw), &back); err != nil || !back.Time.Equal(sample().Time) {
		t.Fatal(err)
	}
	if back.Time = sample().Time; back != sample() {
		t.Errorf("讀回來是 %+v", back)
	}
}

// HAR 規格寫一定要有的欄位都要在，類型也要對。
func TestHAR(t *testing.T) {
	var b bytes.Buffer
	e := &har{w: &b, version: "0.17.0"}
	if err := errors.Join(e.begin(), e.add(sample()), e.add(accesslog.Request{Time: time.UnixMilli(1798524185200), Method: "GET", URI: "/", Host: "shop.localhost", Proto: "HTTP/1.1"}), e.end()); err != nil {
		t.Fatal(err)
	}
	all := decode(t, b.String())
	wantAt(t, all, map[string]any{
		"log/version": "1.2", "log/creator/name": "DevDomain", "log/creator/version": "0.17.0",
		"log/entries/0/time": 200.0, "log/entries/0/timings/send": 0.0, "log/entries/0/timings/wait": 150.0, "log/entries/0/timings/receive": 50.0,
		"log/entries/0/request/method": "POST", "log/entries/0/request/url": "https://api.shop.localhost:8443/api/cart?id=3&q=a%20b&flag", "log/entries/0/request/httpVersion": "HTTP/2.0", "log/entries/0/request/bodySize": 7.0, "log/entries/0/request/headersSize": -1.0,
		"log/entries/0/request/queryString/1/name": "q", "log/entries/0/request/queryString/1/value": "a b", "log/entries/0/request/queryString/2/name": "flag", "log/entries/0/request/headers/2/name": "Referer",
		"log/entries/0/response/status": 500.0, "log/entries/0/response/statusText": "Internal Server Error", "log/entries/0/response/content/mimeType": "application/json", "log/entries/0/response/content/size": 12600.0, "log/entries/0/response/redirectURL": "",
		"log/entries/0/_target": "localhost:53211", "log/entries/1/response/status": 0.0, "log/entries/1/time": 0.0,
	})
	for i := range 2 {
		entry := at(t, all, fmt.Sprintf("log/entries/%d", i))
		for _, path := range []string{"request/cookies", "request/headers", "request/queryString", "response/cookies", "response/headers"} {
			if _, ok := at(t, entry, path).([]any); !ok {
				t.Errorf("第 %d 筆的 %s 沒有東西時也要是空的陣列", i, path)
			}
		}
		if _, ok := at(t, entry, "cache").(map[string]any); !ok {
			t.Errorf("第 %d 筆少了 cache", i)
		}
		started, err := time.Parse(time.RFC3339, at(t, entry, "startedDateTime").(string))
		if err != nil || i == 0 && started.UnixMilli() != 1798524185000 {
			t.Errorf("要寫開始的時間：%v %v", started, err)
		}
	}
	var none bytes.Buffer
	if err := errors.Join((&har{w: &none}).begin(), (&har{w: &none}).end()); err != nil || len(at(t, decode(t, none.String()), "log/entries").([]any)) != 0 {
		t.Errorf("一筆都沒有也要是完整的檔案：%s", none.String())
	}
}

func TestECS(t *testing.T) {
	got := decode(t, one(t, func(w *bytes.Buffer) encoder { return ecs{newJSON(w), "0.17.0"} }, sample()))
	wantAt(t, got, map[string]any{
		"@timestamp": "2026-12-29T06:03:05.200000Z", "ecs/version": "9.6.0",
		"event/kind": "event", "event/category/0": "web", "event/type/0": "access", "event/outcome": "failure", "event/duration": 200_000_000.0, "event/start": "2026-12-29T06:03:05.000000Z", "event/end": "2026-12-29T06:03:05.200000Z",
		"http/version": "2.0", "http/request/method": "POST", "http/request/id": sample().UUID, "http/request/referrer": "https://shop.localhost/", "http/request/body/bytes": 7.0, "http/response/status_code": 500.0, "http/response/body/bytes": 12600.0,
		"url/scheme": "https", "url/domain": "api.shop.localhost", "url/port": 8443.0, "url/path": "/api/cart", "url/query": "id=3&q=a%20b&flag", "url/original": "/api/cart?id=3&q=a%20b&flag", "url/full": "https://api.shop.localhost:8443/api/cart?id=3&q=a%20b&flag",
		"devdomain/answered_by": nil, "client/ip": "10.88.0.1", "source/ip": "10.88.0.1", "user/name": "dev", "user_agent/original": "curl/8.24.0", "tls/version": "1.3", "tls/version_protocol": "tls", "error/message": "壞了", "devdomain/target": "localhost:53211",
	})
	// 除了自己的，最外層只能有 ECS 有定義的
	for name := range got {
		if !strings.Contains(" @timestamp ecs event http url client source user user_agent tls error service devdomain ", " "+name+" ") {
			t.Errorf("ECS 沒有 %s", name)
		}
	}
	bare := decode(t, one(t, func(w *bytes.Buffer) encoder { return ecs{newJSON(w), ""} }, accesslog.Request{Method: "GET", URI: "/", Host: "shop.localhost"}))
	if at(t, bare, "http/response/status_code") != nil || bare["client"] != nil || at(t, bare, "url/query") != nil {
		t.Errorf("不知道的不要寫：%v", bare)
	}
}

// 結構照 OTLP 檔案格式的例子，屬性名稱照 HTTP 的 semantic conventions。
func TestOTLP(t *testing.T) {
	raw := one(t, func(w *bytes.Buffer) encoder { return otlp{newJSON(w), "0.17.0"} }, sample())
	if strings.Count(raw, "\n") != 1 {
		t.Errorf("一筆一行：%s", raw)
	}
	got := decode(t, raw)
	record := at(t, got, "resourceLogs/0/scopeLogs/0/logRecords/0")
	wantAt(t, record, map[string]any{"timeUnixNano": "1798524185000000000", "observedTimeUnixNano": "1798524185200000000", "severityNumber": 17.0, "severityText": "ERROR"}) // 64 位元的要寫成字串
	wantAt(t, got, map[string]any{"resourceLogs/0/resource/attributes/0/key": "service.name", "resourceLogs/0/resource/attributes/0/value/stringValue": "devdomain", "resourceLogs/0/scopeLogs/0/scope/name": "devdomain"})
	attributes := map[string]any{}
	for _, one := range at(t, record, "attributes").([]any) {
		attributes[at(t, one, "key").(string)] = at(t, one, "value")
	}
	for name, want := range map[string]any{
		"http.request.method": map[string]any{"stringValue": "POST"}, "url.scheme": map[string]any{"stringValue": "https"}, "url.path": map[string]any{"stringValue": "/api/cart"}, "url.query": map[string]any{"stringValue": "id=3&q=a%20b&flag"},
		"server.address": map[string]any{"stringValue": "api.shop.localhost"}, "server.port": map[string]any{"intValue": "8443"}, "client.address": map[string]any{"stringValue": "10.88.0.1"}, "network.protocol.version": map[string]any{"stringValue": "2"},
		"http.response.status_code": map[string]any{"intValue": "500"}, "error.type": map[string]any{"stringValue": "500"}, "user_agent.original": map[string]any{"stringValue": "curl/8.24.0"}, "http.response.body.size": map[string]any{"intValue": "12600"},
		"tls.protocol.version": map[string]any{"stringValue": "1.3"}, "http.request.header.referer": map[string]any{"arrayValue": map[string]any{"values": []any{map[string]any{"stringValue": "https://shop.localhost/"}}}},
	} {
		if fmt.Sprint(attributes[name]) != fmt.Sprint(want) {
			t.Errorf("%s 是 %v，要的是 %v", name, attributes[name], want)
		}
	}
	odd := sample()
	odd.Method, odd.Status = "PURGE", 404
	raw = one(t, func(w *bytes.Buffer) encoder { return otlp{newJSON(w), ""} }, odd)
	if !strings.Contains(raw, `"_OTHER"`) || !strings.Contains(raw, `"http.request.method_original"`) || !strings.Contains(raw, `"severityNumber":13`) || strings.Contains(raw, "error.type") {
		t.Errorf("不認得的方法和 4xx：%s", raw)
	}
}

// 假回應、快取這些要說得出是哪一種，不然會以為是伺服器回答的。
func TestAnsweredBy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	caddylog.Append(t, path, caddylog.Line(time.Now(), "shop.localhost", "/a", 200, 5, map[string]any{"dd_up": "/run/devdomain/filter.sock", "dd_at": "cache"}))
	for name, want := range map[string]string{"csv": ",,cache,", "jsonl": `"by":"cache"`, "har": `"_by":"cache"`, "ecs": `"answered_by":"cache"`, "otlp": `{"key":"devdomain.answered_by","value":{"stringValue":"cache"}}`} {
		f, _ := Find(Requests, name)
		var b bytes.Buffer
		if err := Write(&b, f, Source{Path: path}); err != nil || !strings.Contains(b.String(), want) {
			t.Errorf("%s 要有 %s，得到 %s %v", name, want, b.String(), err)
		}
	}
}

// inside 是 Excel 檔裡第一張工作表的內容。
func inside(t *testing.T, b []byte) string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	f, err := z.Open("xl/worksheets/sheet1.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	text, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// Excel 的標題用使用者的語言，CSV 的欄位名稱給程式讀，不能跟著變。
func TestExcelSpeaksTheirLanguage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	caddylog.Append(t, path, caddylog.Line(time.Now(), "shop.localhost", "/a", 200, 5, nil))
	for _, f := range []Format{excelFile, csvFile} {
		var b bytes.Buffer
		if err := Write(&b, f, Source{Path: path, Lang: lang.English}); err != nil {
			t.Fatal(err)
		}
		if f.Name == "xlsx" {
			if got := inside(t, b.Bytes()); !strings.Contains(got, ">Domain<") || strings.Contains(got, "網域") {
				t.Errorf("標題要是英文：%.900s", got)
			}
		} else if !strings.HasPrefix(b.String(), bom+"time,host,method,") {
			t.Errorf("得到 %.200s", b.String())
		}
	}
}

func TestWriteFilters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	now := time.Now().Truncate(time.Second)
	caddylog.Append(t, path,
		caddylog.Line(now.Add(-2*time.Hour), "shop.localhost", "/old", 200, 5, nil), caddylog.Line(now, "shop.localhost", "/a?token=abcdef123456", 200, 5, map[string]any{"dd_ref": "https://x/?password=hunter2", "dd_ua": "curl/8 demo@example.com"}),
		caddylog.Line(now, "blog.localhost", "/b", 500, 5, nil), "壞掉的一行\n")
	write := func(name string, s Source) string {
		t.Helper()
		f, err := Find(Requests, name)
		if err != nil {
			t.Fatal(err)
		}
		s.Path = path
		var b bytes.Buffer
		if err := Write(&b, f, s); err != nil {
			t.Fatal(err)
		}
		if n, err := Count(f, s); err != nil || (name == "combined" && n != strings.Count(b.String(), "\n")) {
			t.Errorf("%s 說會有 %d 筆，%v", name, n, err)
		}
		if name == "xlsx" {
			return inside(t, b.Bytes())
		}
		return b.String()
	}
	for _, f := range Requests {
		got := write(f.Name, Source{Filter: accesslog.Filter{Since: now.Add(-time.Hour), Hosts: []string{"shop.localhost"}}})
		if !strings.Contains(got, "/a") || strings.Contains(got, "/old") || strings.Contains(got, "/b") || strings.Contains(got, "blog.localhost") {
			t.Errorf("%s 沒有照條件：%s", f.Name, got)
		}
		for _, secret := range []string{"abcdef123456", "hunter2", "demo@example.com"} {
			if strings.Contains(got, secret) {
				t.Errorf("%s 沒有遮掉 %s：%s", f.Name, secret, got)
			}
		}
		if !strings.Contains(got, "redacted:secret") { // 標記用英文，每種格式都看得懂
			t.Errorf("%s 看不出有遮：%s", f.Name, got)
		}
	}
	if got := write("combined", Source{Raw: true, Filter: accesslog.Filter{Status: "2xx", Search: "TOKEN"}}); strings.Count(got, "\n") != 1 || !strings.Contains(got, "abcdef123456") || !strings.Contains(got, "hunter2") {
		t.Errorf("選了不要遮：%s", got)
	}
	if _, err := Find(Requests, "xml"); err == nil || !strings.Contains(err.Error(), "combined、") {
		t.Errorf("要列出可以用的：%v", err)
	}
}

// 照 RFC 5424 的文法：<PRI>1 時間 主機 程式 PROCID MSGID SD 訊息。
var rfc5424 = regexp.MustCompile(`^<(\d{1,3})>1 (\S+) (-|[!-~]{1,255}) (-|[!-~]{1,48}) (-|[!-~]{1,128}) (-|[!-~]{1,32}) (-|\[.*\]) \x{FEFF}(.*)$`)

func TestEventsAndMessages(t *testing.T) {
	when := time.Date(2026, 12, 29, 14, 3, 5, 123456789, time.FixedZone("", 8*3600))
	list := []events.Entry{{At: when, Kind: events.Crashed, Text: "shop 的 web 異常停止\ntoken=abcdef123456", Bad: true, Project: "ab12", By: events.AI("claude-code")}, {At: when, Kind: events.Changed, Text: "=1", By: events.Web}}
	each := func(add func(events.Entry) error) error {
		for _, e := range list {
			if err := add(e); err != nil {
				return err
			}
		}
		return nil
	}
	got := map[string]string{}
	for _, f := range Notes {
		var b bytes.Buffer
		if err := WriteEvents(&b, f, lang.Source, each); err != nil {
			t.Fatal(err)
		}
		if got[f.Name] = b.String(); strings.Contains(got[f.Name], "abcdef123456") {
			t.Errorf("%s 沒有遮掉", f.Name)
		}
	}
	line, _, _ := strings.Cut(got["syslog"], "\n")
	m := rfc5424.FindStringSubmatch(line)
	if m == nil || m[1] != "131" || m[2] != "2026-12-29T14:03:05.123456+08:00" || m[4] != "devdomain" || m[6] != "crash" || !strings.HasPrefix(m[8], "shop 的 web 異常停止 token=") || !strings.HasSuffix(m[8], "（claude-code）") {
		t.Errorf("syslog 是 %q，讀到 %q", line, m) // local0 是 16，錯誤是 3：16*8+3
	}
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(got["csv"], bom))).ReadAll()
	if err != nil || len(rows) != 3 || rows[0][2] != "event" || rows[1][4] != "yes" || rows[2][2] != "'=1" || rows[2][3] != "網頁" {
		t.Errorf("CSV 是 %q %v", rows, err)
	}
	first := decode(t, strings.SplitN(got["jsonl"], "\n", 2)[0])
	wantAt(t, first, map[string]any{"kind": "crash", "bad": true, "project": "ab12", "by": "ai:claude-code"})

	path := filepath.Join(t.TempDir(), "caddy.log")
	caddylog.Append(t, path, `{"level":"warn","ts":1798524185.5,"logger":"tls","msg":"certificate expiring"}`+"\n", `{"level":"info","ts":1798524186,"msg":"ok"}`+"\n")
	var b bytes.Buffer
	if err := WriteMessages(&b, syslog, lang.Source, path, accesslog.Filter{}, nil); err != nil {
		t.Fatal(err)
	}
	if m := rfc5424.FindStringSubmatch(strings.SplitN(b.String(), "\n", 2)[0]); m == nil || m[1] != "132" || m[4] != "caddy" || m[8] != "certificate expiring" {
		t.Errorf("Caddy 訊息是 %q", b.String())
	}
}

func TestStatsCSV(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	now := time.Now()
	caddylog.Append(t, path, caddylog.Line(now, "shop.localhost", "/", 200, 5, nil), caddylog.Line(now, "blog.localhost", "/", 499, 5, nil))
	s := stats.Open(filepath.Join(t.TempDir(), "stats.json.gz"), path, func() stats.Options { return stats.Options{Days: 30, Paths: 10} })
	window, _ := stats.Span("1h", now)
	table, err := s.Table(window, nil)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := WriteStats(&b, csvFile, lang.Source, table); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(b.String(), bom))).ReadAll()
	if err != nil || len(rows) != 3 {
		t.Fatalf("%q %v", rows, err)
	}
	if got := strings.Join(rows[1][1:8], ","); got != "blog.localhost,1,0,0,0,0,1" || rows[1][10] != "" { // 中斷的沒有速度
		t.Errorf("得到 %q", rows)
	}
}

func TestFileName(t *testing.T) {
	f, _ := Find(Requests, "ecs")
	if got := f.File("requests", time.Date(2026, 12, 29, 14, 3, 0, 0, time.Local)); got != "devdomain-requests-20261229-1403.ndjson" {
		t.Errorf("得到 %s", got)
	}
}
