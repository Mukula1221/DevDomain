package export

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/accesslog"
)

func newJSON(w io.Writer) *json.Encoder {
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false) // 網址裡的 & 要看得懂
	return e
}

// lines 是一行一個 JSON，欄位跟 GET /api/logs 一樣。https://jsonlines.org/
type lines struct{ json *json.Encoder }

func (lines) begin() error                    { return nil }
func (lines) end() error                      { return nil }
func (e lines) add(r accesslog.Request) error { return e.json.Encode(r) }

type object = map[string]any

// har 是 HAR 1.2，瀏覽器的開發者工具可以匯入。沒有記標頭和內容，只填知道的，其他照規格寫 -1 或空的。
//
// https://webperfwg.org/specs/HAR/Overview.html
type har struct {
	w       io.Writer
	version string
	more    bool
}

func (e *har) begin() error {
	creator, err := json.Marshal(object{"name": "DevDomain", "version": e.version})
	if err != nil {
		return err
	}
	_, err = io.WriteString(e.w, `{"log":{"version":"1.2","creator":`+string(creator)+`,"entries":[`)
	return err
}

func (e *har) end() error {
	_, err := io.WriteString(e.w, "\n]}}\n")
	return err
}

type pair struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func headers(pairs ...pair) []pair {
	return slices.DeleteFunc(append([]pair{}, pairs...), func(p pair) bool { return p.Value == "" })
}

// queryOf 照原本的順序列出問號後面的參數。解不開的照原樣。
func queryOf(query string) []pair {
	out := []pair{}
	for part := range strings.SplitSeq(query, "&") {
		if part == "" {
			continue
		}
		name, value, _ := strings.Cut(part, "=")
		out = append(out, pair{unescape(name), unescape(value)})
	}
	return out
}

func unescape(s string) string {
	if plain, err := url.QueryUnescape(s); err == nil {
		return plain
	}
	return s
}

func (e *har) add(r accesslog.Request) error {
	_, query := split(r.URI)
	wait := r.Millis // 不知道多久開始回應時，全部算在等
	if r.Wait > 0 {
		wait = min(r.Wait, r.Millis)
	}
	entry := object{
		"startedDateTime": r.Start().Format("2006-01-02T15:04:05.000Z07:00"),
		"time":            r.Millis,
		"request": object{
			"method": r.Method, "url": r.URL(), "httpVersion": r.Proto, "cookies": []any{}, "queryString": queryOf(query), "headersSize": -1, "bodySize": r.Received,
			"headers": headers(pair{"Host", r.Host}, pair{"User-Agent", r.Agent}, pair{"Referer", r.Referer}),
		},
		"response": object{
			"status": r.Status, "statusText": http.StatusText(r.Status), "httpVersion": r.Proto, "cookies": []any{}, "headers": headers(pair{"Content-Type", r.Type}),
			"content": object{"size": r.Size, "mimeType": r.Type}, "redirectURL": "", "headersSize": -1, "bodySize": r.Size,
		},
		"cache":   object{},
		"timings": object{"send": 0, "wait": wait, "receive": r.Millis - wait},
	}
	for name, value := range map[string]string{"_target": r.Target, "_branch": r.Branch, "_error": r.Error} { // 自己加的要用底線開頭
		if value != "" {
			entry[name] = value
		}
	}
	b, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	before := "\n"
	if e.more {
		before = ",\n"
	}
	e.more = true
	_, err = io.WriteString(e.w, before+string(b))
	return err
}

// ecs 是 Elastic Common Schema，一行一個 JSON。沒有對應欄位的放在 devdomain 底下。
//
// https://www.elastic.co/docs/reference/ecs
type ecs struct {
	json    *json.Encoder
	version string
}

const ecsVersion = "9.6.0"

func (ecs) begin() error { return nil }
func (ecs) end() error   { return nil }

const utc = "2006-01-02T15:04:05.000000Z"

// protocol 是 HTTP/2.0 後面的數字。
func protocol(r accesslog.Request) string { return strings.TrimPrefix(r.Proto, "HTTP/") }

func (e ecs) add(r accesslog.Request) error {
	path, query := split(r.URI)
	outcome := "success"
	if r.Failed() {
		outcome = "failure"
	}
	request, response := object{"method": r.Method, "body": object{"bytes": r.Received}}, object{"body": object{"bytes": r.Size}}
	address := object{"scheme": r.Scheme(), "domain": r.Host, "port": port(r), "path": path, "original": r.URI, "full": r.URL()}
	event := object{
		"kind": "event", "category": []string{"web"}, "type": []string{"access"}, "outcome": outcome, "module": "devdomain", "dataset": "devdomain.access",
		"duration": int64(r.Millis * float64(time.Millisecond)), "start": r.Start().UTC().Format(utc), "end": r.Time.UTC().Format(utc),
	}
	own := object{"wait_ms": r.Wait}
	out := object{
		"@timestamp": r.Time.UTC().Format(utc), "ecs": object{"version": ecsVersion}, "event": event, "url": address,
		"http": object{"version": protocol(r), "request": request, "response": response}, "service": object{"name": "devdomain", "type": "devdomain", "version": e.version}, "devdomain": own,
	}
	put := func(into object, name string, value string) {
		if value != "" {
			into[name] = value
		}
	}
	if r.Status != 0 {
		response["status_code"] = r.Status
	}
	put(address, "query", query)
	put(request, "id", r.UUID)
	put(event, "id", r.UUID)
	put(request, "referrer", r.Referer)
	put(own, "target", r.Target)
	put(own, "branch", r.Branch)
	put(own, "content_type", r.Type)
	put(own, "page", r.Page)
	if r.IP != "" {
		out["client"], out["source"] = object{"ip": r.IP}, object{"ip": r.IP}
	}
	if r.Agent != "" {
		out["user_agent"] = object{"original": r.Agent}
	}
	if r.User != "" {
		out["user"] = object{"name": r.User}
	}
	if r.TLS != "" {
		out["tls"] = object{"version": strings.TrimPrefix(r.TLS, "tls"), "version_protocol": "tls"}
	}
	if r.Error != "" {
		out["error"] = object{"message": r.Error}
	}
	return e.json.Encode(out)
}

// otlp 是 OpenTelemetry 的 OTLP/JSON logs，照檔案的格式一行一個 resourceLogs。64 位元的整數要寫成字串，enum 用數字。
//
// https://opentelemetry.io/docs/specs/otel/protocol/file-exporter/
// https://opentelemetry.io/docs/specs/semconv/http/http-spans/
type otlp struct {
	json    *json.Encoder
	version string
}

func (otlp) begin() error { return nil }
func (otlp) end() error   { return nil }

var knownMethods = []string{"CONNECT", "DELETE", "GET", "HEAD", "OPTIONS", "PATCH", "POST", "PUT", "TRACE"}

type attributes []object

func (a *attributes) put(key string, value object) {
	*a = append(*a, object{"key": key, "value": value})
}

func (a *attributes) text(key, value string) {
	if value != "" {
		a.put(key, object{"stringValue": value})
	}
}

func (a *attributes) whole(key string, n int64) {
	a.put(key, object{"intValue": strconv.FormatInt(n, 10)})
}

func (a *attributes) decimal(key string, n float64) { a.put(key, object{"doubleValue": n}) }

func nanos(t time.Time) string { return strconv.FormatInt(t.UnixNano(), 10) }

func (e otlp) add(r accesslog.Request) error {
	path, query := split(r.URI)
	severity, level := 9, "INFO"
	switch {
	case r.Status >= 500:
		severity, level = 17, "ERROR"
	case r.Failed():
		severity, level = 13, "WARN"
	}
	var a attributes
	if slices.Contains(knownMethods, r.Method) {
		a.text("http.request.method", r.Method)
	} else {
		a.text("http.request.method", "_OTHER")
		a.text("http.request.method_original", r.Method)
	}
	a.text("url.scheme", r.Scheme())
	a.text("url.path", path)
	a.text("url.query", query)
	a.text("server.address", r.Host)
	a.whole("server.port", int64(port(r)))
	a.text("client.address", r.IP)
	a.text("network.protocol.name", "http")
	a.text("network.protocol.version", strings.TrimSuffix(protocol(r), ".0"))
	if r.Status != 0 {
		a.whole("http.response.status_code", int64(r.Status))
	}
	if r.Status >= 500 {
		a.text("error.type", strconv.Itoa(r.Status))
	}
	a.text("user_agent.original", r.Agent)
	if r.Referer != "" {
		a.put("http.request.header.referer", object{"arrayValue": object{"values": []object{{"stringValue": r.Referer}}}})
	}
	a.whole("http.request.body.size", r.Received)
	a.whole("http.response.body.size", r.Size)
	if r.TLS != "" {
		a.text("tls.protocol.name", "tls")
		a.text("tls.protocol.version", strings.TrimPrefix(r.TLS, "tls"))
	}
	a.text("user.name", r.User)
	a.text("exception.message", r.Error)
	a.decimal("devdomain.duration_ms", r.Millis)
	a.decimal("devdomain.wait_ms", r.Wait)
	a.text("devdomain.target", r.Target)
	a.text("devdomain.branch", r.Branch)
	a.text("devdomain.request_id", r.UUID)

	var resource attributes
	resource.text("service.name", "devdomain")
	resource.text("service.version", e.version)
	record := object{
		"timeUnixNano": nanos(r.Start()), "observedTimeUnixNano": nanos(r.Time), "severityNumber": severity, "severityText": level,
		"body": object{"stringValue": r.Method + " " + r.URL() + " " + strconv.Itoa(r.Status)}, "attributes": a,
	}
	return e.json.Encode(object{"resourceLogs": []object{{
		"resource":  object{"attributes": resource},
		"scopeLogs": []object{{"scope": object{"name": "devdomain", "version": e.version}, "logRecords": []object{record}}},
	}}})
}
