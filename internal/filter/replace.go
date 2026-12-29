package filter

import (
	"bytes"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"devdomain/internal/config"
)

// swap 是一條取代文字的規則。
type swap struct {
	from, to []byte
	re       *regexp.Regexp // 一般的文字是 nil
}

// 「$1x」在 Go 裡是名稱叫 1x 的那一組，跟大家習慣的不一樣。
var groupRE = regexp.MustCompile(`\$(\d+)`)

func newSwaps(list []config.Replace) (out []*swap) {
	for _, x := range list {
		if x.Off {
			continue
		}
		s := &swap{from: []byte(x.From), to: []byte(x.To)}
		if x.Regex {
			re, err := regexp.Compile(x.From)
			if err != nil {
				continue // 存檔時檢查過了，走不到這裡
			}
			s.re, s.to = re, groupRE.ReplaceAll(s.to, []byte("$${$1}"))
		}
		out = append(out, s)
	}
	return out
}

// stage 一邊送一邊換掉其中一段文字。
type stage struct {
	from, to []byte
	held     []byte // 可能是 from 的開頭，要看後面才知道
}

// feed 回傳可以送出去的內容，和換掉幾個地方。last 是後面沒有了。
func (s *stage) feed(p []byte, last bool) (out []byte, n int) {
	data := append(s.held, p...)
	s.held = nil
	for {
		i := bytes.Index(data, s.from)
		if i < 0 {
			break
		}
		out = append(append(out, data[:i]...), s.to...)
		data = data[i+len(s.from):]
		n++
	}
	keep := 0
	if !last {
		for keep = min(len(s.from)-1, len(data)); keep > 0 && !bytes.HasSuffix(data, s.from[:keep]); keep-- {
		}
	}
	s.held = slices.Clone(data[len(data)-keep:])
	return append(out, data[:len(data)-keep]...), n
}

// swapper 送出回應之前先把文字換掉。
type swapper struct {
	http.ResponseWriter
	rules  []*swap
	most   int64 // 用正規表示式時，最多先收多少
	head   bool
	wrote  bool
	on     bool
	stages []*stage
	whole  bool   // 有正規表示式，要收完才知道有沒有符合
	body   []byte // 收到一半的
	count  int
}

func (s *swapper) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// 內容換過之後就不對的標頭。留著 Etag 的話，改了規則瀏覽器還是用舊的。
var aboutContent = []string{"Content-Length", "Etag", "Last-Modified", "Accept-Ranges", "Content-Md5", "Digest", "Content-Digest", "Repr-Digest"}

func (s *swapper) WriteHeader(code int) {
	if !s.wrote && code >= 200 {
		s.wrote = true
		h := s.Header()
		s.whole = slices.ContainsFunc(s.rules, func(x *swap) bool { return x.re != nil })
		stream := strings.HasPrefix(h.Get("Content-Type"), "text/event-stream")
		s.on = code != http.StatusPartialContent && isText(h.Get("Content-Type")) && words(h.Values("Content-Encoding")) == nil && h.Get("X-DevDomain-Page") == "" && !(s.whole && stream)
		if s.on {
			for _, name := range aboutContent {
				delete(h, name)
			}
			for _, x := range s.rules {
				s.stages = append(s.stages, &stage{from: x.from, to: x.to})
			}
		}
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *swapper) Write(p []byte) (int, error) {
	if !s.wrote {
		s.WriteHeader(http.StatusOK)
	}
	switch {
	case !s.on:
		return s.ResponseWriter.Write(p)
	case !s.whole:
		return len(p), s.pass(p, false)
	}
	s.body = append(s.body, p...)
	if int64(len(s.body)) > s.most { // 太大的照原樣送
		s.on = false
		_, err := s.ResponseWriter.Write(s.body)
		s.body = nil
		return len(p), err
	}
	return len(p), nil
}

func (s *swapper) pass(p []byte, last bool) error {
	for _, x := range s.stages {
		var n int
		p, n = x.feed(p, last)
		s.count += n
	}
	if len(p) == 0 {
		return nil
	}
	_, err := s.ResponseWriter.Write(p)
	return err
}

// done 在回應好好送完之後呼叫，送出還留著的。寫不進去是瀏覽器已經斷線了。
func (s *swapper) done() {
	if !s.on || s.head {
		return
	}
	if !s.whole {
		s.pass(nil, true)
		return
	}
	for _, x := range s.rules {
		if x.re == nil {
			s.count += bytes.Count(s.body, x.from)
			s.body = bytes.ReplaceAll(s.body, x.from, x.to)
			continue
		}
		s.count += len(x.re.FindAllIndex(s.body, -1))
		s.body = x.re.ReplaceAll(s.body, x.to)
	}
	s.ResponseWriter.Write(s.body)
}

// isText 是不是文字類的內容。
func isText(contentType string) bool {
	kind, _, _ := strings.Cut(strings.ToLower(contentType), ";")
	kind = strings.TrimSpace(kind)
	return strings.HasPrefix(kind, "text/") || strings.HasSuffix(kind, "+json") || strings.HasSuffix(kind, "+xml") ||
		slices.Contains([]string{"application/json", "application/javascript", "application/x-javascript", "application/ecmascript", "application/xml", "application/x-ndjson", "application/graphql", "application/x-www-form-urlencoded"}, kind)
}
