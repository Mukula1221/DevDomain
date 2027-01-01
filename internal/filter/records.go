package filter

import (
	"cmp"
	"encoding/hex"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/filter/journal"
	"devdomain/internal/host/control"
	"devdomain/internal/mask"
)

// record 是正在記的一個請求。每個欄位都要拿著 records 的鎖才能讀寫，標頭放進來之後就不會再改。
// 內容不在這裡，一段一段寫進檔案了。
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

	said  int     // 總共有幾則訊息
	sizes []int64 // 留下的每一則用了多少，舊的在前面
	used  int64   // sizes 的總和

	mock     *MockUse
	network  *NetworkUse
	cache    string // Cache-Status 裡的說法，例如 hit
	mirror   *MirrorUse
	replaced int // 換掉幾個地方

	item    *journal.Item
	waits   int        // 結束之後還要等幾件事，例如複製請求的結果。等到了才算寫完
	gone    bool       // 寫完、清掉，或寫不進去了。之後來的都不用記
	writing sync.Mutex // 一次只寫一份，檔案裡的順序才會跟這裡一樣。要先拿這個再拿 records 的鎖
}

// 沒有好好結束的原因。
const (
	Gone    = "gone"    // 瀏覽器中途關掉
	Broken  = "broken"  // 伺服器中途斷掉
	Dropped = "dropped" // 模擬網路斷線
	Stopped = "stopped" // DevDomain 中途停掉
)

// Origin 是重送的那一筆，原本的結果。原本的可能先被刪掉，所以留著要比的。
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

// content 是請求或回應的內容有多大，和留下前面的多少。
type content struct {
	size int64 // 全部有多大
	kept int64
}

// message 是 WebSocket 的一則訊息。
type message struct {
	At   time.Time
	Sent bool   // 瀏覽器送出的
	Kind string // text、binary、close
	Size int64
	data []byte
}

// messageCost 是每一則訊息除了內容之外大約用多少。
const messageCost = 100

// records 是記下的請求。寫完的在檔案裡，還沒寫完的才放在 list。
type records struct {
	journal *journal.Journal

	mu     sync.Mutex
	list   []*record // 舊的在前面
	tick   int64
	body   int64  // 每個內容最多留多少
	sealed int64  // 寫完過幾筆
	fresh  []last // 最近寫完的，畫面每秒來問的時候，不用再從檔案找

	found atomic.Pointer[found]
}

// found 是上一次在檔案裡找到的。看一筆的時候，標頭、內容和訊息會分開來拿。
type found struct {
	id         string
	generation int64
	saved
	reader
}

// last 是最近寫完的一筆，n 是第幾個寫完的。
type last struct {
	n int64
	Summary
}

// mostFresh 是 fresh 最多留幾筆。一秒內超過這麼多的話，清單會從檔案重新找一次。
const mostFresh = 2000

func (s *records) limit(body int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.body = body
}

// now 變了，代表清單上看得到的東西有變。
func (s *records) now() int64 {
	deleted := s.journal.Generation()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tick + deleted
}

// begin 寫進檔案才回來。寫不進去的就不記了，不影響請求。
func (s *records) begin(r *record) *record {
	item, err := s.journal.Begin(keyOf(r.id), r.save().encode())
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.item, r.gone = item, err != nil; r.gone {
		return r
	}
	s.list = append(s.list, r)
	s.tick++
	return r
}

// update 改清單上看得到的東西。
func (s *records) update(r *record, change func(*record)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !r.gone {
		change(r)
		s.tick++
	}
}

// write 把現在的樣子寫進檔案。當掉的話，看得到的就是最後一次寫的。
func (s *records) write(r *record) {
	r.writing.Lock()
	defer r.writing.Unlock()
	s.mu.Lock()
	if r.gone {
		s.mu.Unlock()
		return
	}
	b := r.save().encode()
	s.mu.Unlock()
	r.item.State(b)
}

// add 先寫進檔案才回來，呼叫的人再往下送。
func (s *records) add(r *record, which Side, p []byte) {
	s.mu.Lock()
	c, kind := &r.request, kindAsk
	if which == reply {
		c, kind = &r.response, kindReply
	}
	if r.gone || len(p) == 0 {
		s.mu.Unlock()
		return
	}
	c.size += int64(len(p))
	p = p[:min(int64(len(p)), max(s.body-c.kept, 0))]
	c.kept += int64(len(p))
	s.mu.Unlock()
	if len(p) > 0 {
		r.item.Add(kind, p)
	}
}

// say 記下一則訊息。太多時不要最舊的。
func (s *records) say(r *record, m message) {
	r.writing.Lock()
	defer r.writing.Unlock()
	s.mu.Lock()
	if r.gone {
		s.mu.Unlock()
		return
	}
	m.data = m.data[:min(int64(len(m.data)), s.body)]
	grown, drop := messageCost+int64(len(m.data)), 0
	for r.used+grown > max(s.body, grown) {
		r.used -= r.sizes[drop]
		drop++
	}
	r.sizes = append(slices.Clone(r.sizes[drop:]), grown)
	r.used += grown
	r.said++
	s.tick++
	s.mu.Unlock()
	r.item.Replace(kindMessage, m.encode(), drop)
}

// hold 說結束之後還有一件事要等，做完要呼叫 release。
func (s *records) hold(r *record) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.waits++
}

func (s *records) release(r *record, change func(*record)) {
	s.update(r, func(r *record) { change(r); r.waits-- })
	s.seal(r)
}

// end 結束一筆。
func (s *records) end(r *record, change func(*record)) {
	s.update(r, change)
	s.seal(r)
}

// seal 在沒有別的要等時，把這一筆寫完，之後從檔案讀。
func (s *records) seal(r *record) {
	r.writing.Lock()
	defer r.writing.Unlock()
	s.mu.Lock()
	if r.gone || r.ended.IsZero() {
		s.mu.Unlock()
		return
	}
	all, at, waiting := r.save(), r.ended, r.waits > 0
	s.mu.Unlock()
	if waiting { // 等的時候當掉，也要知道已經結束了
		r.item.State(all.encode())
		return
	}
	err := r.item.Seal(at, all.encode())
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.gone { // 寫的時候剛好按了清除
		return
	}
	s.forget(r)
	if err != nil {
		return
	}
	s.sealed++
	if s.fresh = append(s.fresh, last{s.sealed, all.Summary}); len(s.fresh) > 2*mostFresh {
		s.fresh = slices.Clone(s.fresh[mostFresh:])
	}
}

func (s *records) forget(r *record) {
	r.gone = true
	s.list = slices.DeleteFunc(s.list, func(x *record) bool { return x == r })
	s.tick++
}

// abandon 不再記手上的，寫不進去了。已經寫的那些，下次打開 DevDomain 時會列成中途停止。
func (s *records) abandon() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range slices.Clone(s.list) {
		s.forget(r)
	}
	s.tick++
}

// stop 是 DevDomain 要停了，手上的都寫完。
func (s *records) stop() {
	s.mu.Lock()
	left := slices.Clone(s.list)
	for _, r := range left {
		if r.waits = 0; r.ended.IsZero() {
			r.ended, r.broken = time.Now(), cmp.Or(r.broken, Stopped)
		}
	}
	s.mu.Unlock()
	for _, r := range left {
		s.seal(r)
	}
}

// drop 不要手上符合的。
func (s *records) drop(match func(*record) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range slices.Clone(s.list) {
		if match(r) {
			s.forget(r)
			r.item.Drop()
		}
	}
}

// clear 清掉在這幾個地方記下的，沒有寫就是全部。
func (s *records) clear(of []string) error {
	s.drop(func(r *record) bool { return of == nil || slices.Contains(of, r.of) })
	if of == nil {
		return s.journal.Clear()
	}
	_, err := s.journal.Remove(func(e *journal.Entry) bool { return slices.Contains(of, summaryOf(e).Of) })
	return err
}

// remove 清掉符合的。還在進行中的留著，畫面上還在跑。
func (s *records) remove(match func(accesslog.Request) bool) error {
	s.drop(func(r *record) bool { return !r.ended.IsZero() && match(r.save().Request) })
	_, err := s.journal.Remove(func(e *journal.Entry) bool { return match(summaryOf(e).Request) })
	return err
}

// reader 讀得到一筆的內容，還沒寫完的和寫完的都可以。
type reader interface {
	Read(journal.Kind) ([][]byte, error)
}

// find 找一筆。near 是大概什麼時候結束的，不知道就給零。
func (s *records) find(id string, near time.Time) (saved, reader, bool) {
	for range 2 { // 找完手上的，剛好寫完了，再找檔案就有。反過來也可能剛好開始
		s.mu.Lock()
		if i := slices.IndexFunc(s.list, func(r *record) bool { return r.id == id }); i >= 0 {
			defer s.mu.Unlock()
			return s.list[i].save(), s.list[i].item, true
		}
		s.mu.Unlock()
		generation := s.journal.Generation()
		if x := s.found.Load(); x != nil && x.id == id && x.generation == generation {
			return x.saved, x.reader, true
		}
		if e, ok := s.journal.Find(keyOf(id), near); ok {
			if all, err := decode(e.State); err == nil {
				s.found.Store(&found{id, generation, all, e})
				return all, e, true
			}
		}
	}
	return saved{}, nil, false
}

// starting 找編號是這樣開頭的，dash 有沒有都可以。
func (s *records) starting(prefix string) (id string, ok bool) {
	for _, x := range s.running() {
		if strings.HasPrefix(x.UUID, prefix) {
			return x.UUID, true
		}
	}
	plain := strings.ReplaceAll(prefix, "-", "")
	if len(plain) > 32 {
		return "", false
	}
	low, err := hex.DecodeString(plain + strings.Repeat("0", 32-len(plain)))
	if err != nil {
		return "", false
	}
	high, _ := hex.DecodeString(plain + strings.Repeat("f", 32-len(plain)))
	e, ok := s.journal.Between(journal.ID(low), journal.ID(high))
	if !ok {
		return "", false
	}
	return summaryOf(e).UUID, true
}

// running 是還沒寫完的，新的在前面。
func (s *records) running() []Summary {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Summary, 0, len(s.list))
	for _, r := range slices.Backward(s.list) {
		out = append(out, r.save().Summary)
	}
	return out
}

// messages 是第 after 則之後的。from 是回傳的第一則是第幾則，從 0 開始。
func (s *records) messages(id string, after int) (out []message, from int) {
	s.mu.Lock()
	i := slices.IndexFunc(s.list, func(r *record) bool { return r.id == id })
	if i >= 0 {
		r := s.list[i]
		s.mu.Unlock()
		r.writing.Lock() // 剛好在寫的話，則數和內容會差一則
		defer r.writing.Unlock()
	} else {
		s.mu.Unlock()
	}
	all, kept, ok := s.find(id, time.Time{})
	if !ok {
		return nil, 0
	}
	parts, err := kept.Read(kindMessage)
	if err != nil {
		return nil, 0
	}
	first := all.Messages - len(parts)
	start := min(max(after, first, 0), all.Messages)
	for _, b := range parts[start-first:] {
		out = append(out, decodeMessage(b))
	}
	return out, start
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

func copied[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func info(h http.Header, size, kept int64) ContentInfo {
	return ContentInfo{Type: h.Get("Content-Type"), Encoding: strings.ToLower(h.Get("Content-Encoding")), Size: size, Kept: kept}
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
