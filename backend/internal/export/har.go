package export

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"iter"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"devdomain/internal/accesslog"
	"devdomain/internal/filter"
	"devdomain/internal/mask"
	"devdomain/lang"
)

// Kept 是記下的完整內容，由 internal/filter 提供。
type Kept interface {
	Oldest(since time.Time) iter.Seq[filter.Summary]     // 舊的在前面，進行中的在最後
	Near(id string, at time.Time) (filter.Summary, bool) // 大概在 at 結束的那一筆
	Detail(id string) (filter.Detail, bool)
	Content(id string, which filter.Side) (filter.Content, bool)
	Messages(id string, after int) (out []filter.Message, from int)
}

// har 是 HAR 1.2，瀏覽器的開發者工具可以匯入。有記錄完整內容的會有全部的標頭和內容，其他的只填知道的，照規格寫 -1 或空的。
//
// https://webperfwg.org/specs/HAR/Overview.html
type har struct {
	w       io.Writer
	version string
	kept    Kept // 沒有在記是 nil
	raw     bool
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
	var d filter.Detail
	full := false
	if e.kept != nil {
		if _, full = e.kept.Near(r.UUID, r.Time); full {
			d, full = e.kept.Detail(r.UUID)
		}
	}
	start := r.Start()
	if full {
		if start = d.Started; d.Ended.IsZero() { // 還在進行中，先算到現在
			r.Millis = float64(time.Since(start).Microseconds()) / 1000
		}
	}
	_, query := split(r.URI)
	wait := r.Millis // 不知道多久開始回應時，全部算在等
	if r.Wait > 0 {
		wait = min(r.Wait, r.Millis)
	}
	request := object{
		"method": r.Method, "url": r.URL(), "httpVersion": r.Proto, "cookies": []any{}, "queryString": queryOf(query), "headersSize": -1, "bodySize": r.Received,
		"headers": headers(pair{"Host", r.Host}, pair{"User-Agent", r.Agent}, pair{"Referer", r.Referer}),
	}
	content := object{"size": r.Size, "mimeType": r.Type}
	response := object{
		"status": r.Status, "statusText": http.StatusText(r.Status), "httpVersion": r.Proto, "cookies": []any{}, "headers": headers(pair{"Content-Type", r.Type}),
		"content": content, "redirectURL": "", "headersSize": -1, "bodySize": r.Size,
	}
	entry := object{
		"startedDateTime": start.Format("2006-01-02T15:04:05.000Z07:00"), "time": r.Millis, "request": request, "response": response, "cache": object{},
		"timings": object{"send": 0, "wait": wait, "receive": r.Millis - wait},
	}
	if full {
		e.fill(entry, request, response, content, d)
	}
	for name, value := range map[string]string{"_target": r.Target, "_branch": r.Branch, "_by": r.By, "_error": r.Error} { // 自己加的要用底線開頭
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

// fill 填上記下的標頭和內容。
func (e *har) fill(entry, request, response, content object, d filter.Detail) {
	request["headers"], response["headers"] = e.headers(d.RequestHeaders), e.headers(d.ResponseHeaders)
	asked, replied := toHeader(d.RequestHeaders), toHeader(d.ResponseHeaders)
	if e.raw { // 遮掉之後都是一樣的標記，拆開來沒有意義
		request["cookies"], response["cookies"] = cookies((&http.Request{Header: asked}).Cookies()), cookies((&http.Response{Header: replied}).Cookies())
	}
	response["redirectURL"] = e.text(replied.Get("Location"))
	if d.Broken != "" {
		entry["_error"] = d.Broken
	}
	if c, ok := e.kept.Content(d.UUID, filter.Ask); ok && len(c.Data) > 0 {
		post := object{"mimeType": c.Type, "text": ""}
		if e.put(post, c); post["encoding"] != nil { // 規格沒有說不是文字的要怎麼寫
			post["comment"] = post["encoding"]
			delete(post, "encoding")
		}
		request["postData"] = post
	}
	if c, ok := e.kept.Content(d.UUID, filter.Reply); ok {
		content["size"], content["mimeType"] = len(c.Data), c.Type
		e.put(content, c)
	}
	if d.Status == http.StatusSwitchingProtocols {
		said, _ := e.kept.Messages(d.UUID, 0)
		messages := []object{}
		for _, m := range said {
			messages = append(messages, e.message(m))
		}
		entry["_resourceType"], entry["_webSocketMessages"] = "websocket", messages
	}
}

// text 是要遮掉的時候遮過的文字。
func (e *har) text(s string) string {
	if e.raw {
		return s
	}
	return mask.TextIn(lang.English, s)
}

func (e *har) headers(lines []filter.HeaderLine) []pair {
	out := []pair{}
	for _, h := range lines {
		if h.Secret && !e.raw {
			h.Value = mask.Secret
		}
		out = append(out, pair{h.Name, e.text(h.Value)})
	}
	return out
}

// put 放進內容。不是文字的用 base64，要遮掉的時候不放，因為看不出裡面有什麼。
func (e *har) put(into object, c filter.Content) {
	switch {
	case !c.Raw && utf8.Valid(c.Data):
		into["text"] = e.text(string(c.Data))
	case e.raw:
		into["text"], into["encoding"] = base64.StdEncoding.EncodeToString(c.Data), "base64"
	default:
		into["comment"] = "not text, left out"
		return
	}
	if c.Cut {
		into["comment"] = "truncated"
	}
}

// message 照 Chrome 匯出的寫法。
func (e *har) message(m filter.Message) object {
	kind, data := "receive", ""
	if m.Sent {
		kind = "send"
	}
	switch {
	case m.Kind == "text":
		data = e.text(strings.ToValidUTF8(string(m.Data), "\ufffd"))
	case e.raw:
		data = base64.StdEncoding.EncodeToString(m.Data)
	}
	return object{"type": kind, "time": float64(m.At.UnixMicro()) / 1e6, "opcode": map[string]int{"text": 1, "binary": 2, "close": 8}[m.Kind], "data": data}
}

func toHeader(lines []filter.HeaderLine) http.Header {
	h := http.Header{}
	for _, x := range lines {
		h[x.Name] = append(h[x.Name], x.Value)
	}
	return h
}

func cookies(all []*http.Cookie) []object {
	out := []object{}
	for _, c := range all {
		one := object{"name": c.Name, "value": c.Value}
		for name, value := range map[string]string{"path": c.Path, "domain": c.Domain} {
			if value != "" {
				one[name] = value
			}
		}
		for name, on := range map[string]bool{"httpOnly": c.HttpOnly, "secure": c.Secure} {
			if on {
				one[name] = true
			}
		}
		if !c.Expires.IsZero() {
			one["expires"] = c.Expires.Format(time.RFC3339)
		}
		out = append(out, one)
	}
	return out
}
