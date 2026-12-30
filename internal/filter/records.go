package filter

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/host/control"
	"devdomain/internal/mask"
)

// record 是記下的一個請求。每個欄位都要拿著 records 的鎖才能讀寫，標頭放進來之後就不會再改。
type record struct {
	id     string // Caddy 給的編號，跟連線記錄裡的一樣
	of     string // 在哪裡打開記錄的，engine.SiteKey 或 ProjectKey
	replay *Origin

	method, host, uri, proto, tls, ip string

	started, answered, ended time.Time

	asked    http.Header
	replied  http.Header
	trailers http.Header
	request  content
	response content
	status   int

	served control.Served
	broken string // 沒有好好結束的原因，看 Gone 那幾個

	messages []message
	said     int   // 總共有幾則
	kept     int64 // messages 用了多少

	mock     *MockUse
	network  *NetworkUse
	cache    string // Cache-Status 裡的說法，例如 hit
	mirror   *MirrorUse
	replaced int // 換掉幾個地方

	cost int64
	gone bool // 已經丟掉了，之後來的內容都不用記
}

// 沒有好好結束的原因。
const (
	Gone    = "gone"    // 瀏覽器中途關掉
	Broken  = "broken"  // 伺服器中途斷掉
	Dropped = "dropped" // 模擬網路斷線
)

// Origin 是重送的那一筆，原本的結果。原本的可能先被丟掉，所以留著要比的。
type Origin struct {
	UUID   string  `json:"uuid"`
	Edited bool    `json:"edited"` // 改過才送的
	Status int     `json:"status"`
	Millis float64 `json:"millis"`
	Size   int64   `json:"size"`
	Same   *bool   `json:"same"` // 內容一不一樣。還沒收完是 null

	sum [32]byte
}

// MockUse 是用了哪一個假回應。
type MockUse struct {
	Method string `json:"method"`
	Path   string `json:"path"`
}

// NetworkUse 是模擬網路對這個請求做了什麼。
type NetworkUse struct {
	Delay  float64 `json:"delay"` // 毫秒
	Failed bool    `json:"failed"`
}

// MirrorUse 是複製的那一份的結果。
type MirrorUse struct {
	Target string  `json:"target"`
	Status int     `json:"status"`
	Millis float64 `json:"millis"`
	Size   int64   `json:"size"`
	Error  string  `json:"error"` // no-answer、timeout、too-big、busy
	Done   bool    `json:"done"`
}

// Side 是要看哪一邊的內容。
type Side int

const (
	Ask   Side = iota // 請求
	Reply             // 回應
)

const ask, reply = Ask, Reply

// content 是請求或回應的內容，只留前面的一段。
type content struct {
	data []byte // 只會往後加，所以拿出去的一段不用複製
	size int64  // 全部有多大
}

// message 是 WebSocket 的一則訊息。
type message struct {
	At   time.Time
	Sent bool   // 瀏覽器送出的
	Kind string // text、binary、close
	Size int64
	data []byte
}

// 每一筆和每一則訊息除了內容之外大約用多少記憶體。
const recordCost, messageCost = 1000, 100

// records 是記下的全部請求，只放在記憶體裡。
type records struct {
	mu     sync.Mutex
	list   []*record // 舊的在前面
	used   int64
	tick   int64
	keep   int
	body   int64
	memory int64
}

func (s *records) limit(keep int, body, memory int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keep, s.body, s.memory = keep, body, memory
	s.trim()
}

// now 變了，代表清單上看得到的東西有變。
func (s *records) now() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tick
}

func (s *records) empty() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.list) == 0
}

func (s *records) begin(r *record) *record {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.cost = recordCost + int64(len(r.uri)) + headerSize(r.asked)
	s.used += r.cost
	s.list = append(s.list, r)
	s.tick++
	s.trim()
	return r
}

// update 改清單上看得到的東西。
func (s *records) update(r *record, change func(*record)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.gone {
		return
	}
	before := headerSize(r.replied) + headerSize(r.trailers)
	change(r)
	s.charge(r, headerSize(r.replied)+headerSize(r.trailers)-before)
	s.tick++
	s.trim()
}

// add 記下經過的一段內容。
func (s *records) add(r *record, which Side, p []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.gone || len(p) == 0 {
		return
	}
	c := &r.request
	if which == reply {
		c = &r.response
	}
	c.size += int64(len(p))
	if room := s.body - int64(len(c.data)); room > 0 {
		before := cap(c.data)
		c.data = append(c.data, p[:min(room, int64(len(p)))]...)
		s.charge(r, int64(cap(c.data)-before))
		s.trim()
	}
}

// say 記下一則訊息。太多時丟掉最舊的。
func (s *records) say(r *record, m message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.gone {
		return
	}
	m.data = slices.Clip(m.data[:min(int64(len(m.data)), s.body)])
	r.messages = append(r.messages, m)
	r.said++
	grown := messageCost + int64(len(m.data))
	for r.kept+grown > max(s.body, grown) {
		old := messageCost + int64(len(r.messages[0].data))
		r.messages = slices.Delete(r.messages, 0, 1)
		r.kept -= old
		s.charge(r, -old)
	}
	r.kept += grown
	s.charge(r, grown)
	s.trim()
}

func (s *records) charge(r *record, n int64) {
	r.cost += n
	s.used += n
}

// trim 丟到放得下為止。最新的一定留著。
func (s *records) trim() {
	for len(s.list) > 1 && (len(s.list) > s.keep || s.used > s.memory) {
		i := slices.IndexFunc(s.list[:len(s.list)-1], func(r *record) bool { return !r.ended.IsZero() })
		s.remove(max(i, 0))
	}
}

func (s *records) remove(i int) {
	r := s.list[i]
	r.gone = true
	s.used -= r.cost
	s.list = slices.Delete(s.list, i, i+1)
	s.tick++
}

// clear 清掉在這幾個地方記下的，沒有寫就是全部。
func (s *records) clear(of []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.list) - 1; i >= 0; i-- {
		if of == nil || slices.Contains(of, s.list[i].of) {
			s.remove(i)
		}
	}
}

// drop 清掉符合的。還在進行中的留著，畫面上還在跑。
func (s *records) drop(match func(accesslog.Request) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.list) - 1; i >= 0; i-- {
		if r := s.list[i]; !r.ended.IsZero() && match(r.summary().Request) {
			s.remove(i)
		}
	}
}

func (s *records) find(id string) *record {
	for _, r := range s.list {
		if r.id == id {
			return r
		}
	}
	return nil
}

func (s *records) content(id string, which Side) (content, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.find(id)
	if r == nil {
		return content{}, false
	}
	c := r.request
	if which == reply {
		c = r.response
	}
	c.data = slices.Clip(c.data)
	return c, true
}

// messages 是第 after 則之後的。from 是回傳的第一則是第幾則，從 0 開始。
func (s *records) messages(id string, after int) (out []message, from int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.find(id)
	if r == nil {
		return nil, 0
	}
	first := r.said - len(r.messages)
	from = min(max(after, first), r.said)
	return slices.Clone(r.messages[from-first:]), from
}

// Summary 是清單上的一列。前半跟連線記錄的一樣，還在進行中的 Time 是開始的時間，Millis 是 0。
type Summary struct {
	accesslog.Request
	Of       string    `json:"of"`
	Started  time.Time `json:"started"`
	Ended    time.Time `json:"ended"` // 還在進行中是 0001 年
	Broken   string    `json:"broken"`
	Replay   bool      `json:"replay"`
	Messages int       `json:"messages"` // WebSocket 有幾則
}

// HeaderLine 是一行標頭。
type HeaderLine struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Secret bool   `json:"secret"` // 登入用的，畫面上先遮起來
}

// ContentInfo 是內容的說明，內容本身另外拿。
type ContentInfo struct {
	Type     string `json:"type"`
	Encoding string `json:"encoding"` // 還沒解開的壓縮方式
	Size     int64  `json:"size"`     // 全部有多大
	Kept     int64  `json:"kept"`     // 留下多少
}

// Detail 是一筆的全部，不含內容。
type Detail struct {
	Summary
	RequestHeaders  []HeaderLine `json:"requestHeaders"`
	ResponseHeaders []HeaderLine `json:"responseHeaders"`
	Trailers        []HeaderLine `json:"trailers"`
	Request         ContentInfo  `json:"request"`
	Response        ContentInfo  `json:"response"`
	Origin          *Origin      `json:"origin"`
	Mock            *MockUse     `json:"mock"`
	Network         *NetworkUse  `json:"network"`
	Cache           string       `json:"cache"`
	Mirror          *MirrorUse   `json:"mirror"`
	Replaced        int          `json:"replaced"`
}

func (r *record) summary() Summary {
	host, port := accesslog.SplitHost(r.host)
	out := Summary{
		Request: accesslog.Request{
			Time: r.started, Host: host, Port: port, Method: r.method, URI: r.uri, Status: r.status, Size: r.response.size, Received: r.request.size, UUID: r.id,
			Target: r.served.Target, Branch: r.served.Branch, By: r.served.By, Proto: r.proto, TLS: r.tls, IP: r.ip,
			Agent: r.asked.Get("User-Agent"), Referer: r.asked.Get("Referer"), Type: r.replied.Get("Content-Type"), Page: r.replied.Get("X-DevDomain-Page"),
		},
		Of: r.of, Started: r.started, Ended: r.ended, Broken: r.broken, Replay: r.replay != nil, Messages: r.said,
	}
	if !r.answered.IsZero() {
		out.Wait = millis(r.answered.Sub(r.started))
	}
	if !r.ended.IsZero() {
		out.Time, out.Millis = r.ended, max(millis(r.ended.Sub(r.started)), 0.001) // 0 是不知道花多久
	}
	return out
}

func millis(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

func (s *records) summaries() []Summary {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Summary, 0, len(s.list))
	for _, r := range slices.Backward(s.list) {
		out = append(out, r.summary())
	}
	return out
}

func (s *records) detail(id string) (Detail, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.find(id)
	if r == nil {
		return Detail{}, false
	}
	out := Detail{
		Summary:        r.summary(),
		RequestHeaders: lines(r.asked), ResponseHeaders: lines(r.replied), Trailers: lines(r.trailers), Request: r.request.info(r.asked), Response: r.response.info(r.replied),
		Cache: r.cache, Replaced: r.replaced,
	}
	// 這幾個之後還會改，要複製一份
	out.Origin, out.Mock, out.Network, out.Mirror = copied(r.replay), copied(r.mock), copied(r.network), copied(r.mirror)
	return out, true
}

func copied[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func (c content) info(h http.Header) ContentInfo {
	return ContentInfo{Type: h.Get("Content-Type"), Encoding: strings.ToLower(h.Get("Content-Encoding")), Size: c.size, Kept: int64(len(c.data))}
}

func lines(h http.Header) []HeaderLine {
	out := []HeaderLine{}
	for name, values := range h {
		for _, v := range values {
			out = append(out, HeaderLine{Name: name, Value: v, Secret: mask.SecretHeader(name, v)})
		}
	}
	slices.SortStableFunc(out, func(a, b HeaderLine) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func headerSize(h http.Header) (n int64) {
	for name, values := range h {
		for _, v := range values {
			n += int64(len(name) + len(v) + 32)
		}
	}
	return n
}
