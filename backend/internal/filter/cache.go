package filter

import (
	"container/list"
	"crypto/sha256"
	"fmt"
	"maps"
	"net/http"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"devdomain/internal/host/control"
)

// cache 是存下來的回應，全部的網域一起算大小。
type cache struct {
	mu    sync.Mutex
	items map[string][]*cached // 同一個網址可能有好幾份，照 Vary 分
	order list.List            // *cached，最近用到的在前面
	used  int64
	most  int64
}

// cached 是存下來的一份。存好之後不會再改。
type cached struct {
	key, site, path string
	vary            map[string]string // 伺服器說會依這些標頭給不一樣的內容
	status          int
	header          http.Header
	body            []byte
	stored, until   time.Time
	at              *list.Element
}

func (c *cached) size() int64 { return int64(len(c.key)+len(c.body)) + headerSize(c.header) + 500 }

func (c *cached) fits(h http.Header) bool {
	for name, value := range c.vary {
		if joined(h, name) != value {
			return false
		}
	}
	return true
}

func joined(h http.Header, name string) string { return strings.Join(h.Values(name), ",") }

func (c *cache) limit(most int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.most = most
	c.trim()
}

// find 找出還沒過期的一份。other 是有存過，但是給別種請求的。
func (c *cache) find(key string, h http.Header) (got *cached, other bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, x := range slices.Clone(c.items[key]) {
		switch {
		case !x.until.After(time.Now()):
			c.remove(x)
		case x.fits(h):
			c.order.MoveToFront(x.at)
			return x, false
		default:
			other = true
		}
	}
	return nil, other
}

func (c *cache) put(x *cached) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, old := range slices.Clone(c.items[x.key]) {
		if maps.Equal(old.vary, x.vary) {
			c.remove(old)
		}
	}
	if c.items == nil {
		c.items = map[string][]*cached{}
	}
	c.items[x.key] = append(c.items[x.key], x)
	x.at = c.order.PushFront(x)
	c.used += x.size()
	c.trim()
}

// trim 放不下時，先丟最久沒用到的。
func (c *cache) trim() {
	for c.used > c.most && c.order.Len() > 0 {
		c.remove(c.order.Back().Value.(*cached))
	}
}

func (c *cache) remove(x *cached) {
	c.order.Remove(x.at)
	c.used -= x.size()
	if c.items[x.key] = slices.DeleteFunc(c.items[x.key], func(y *cached) bool { return y == x }); len(c.items[x.key]) == 0 {
		delete(c.items, x.key)
	}
}

func (c *cache) drop(which func(*cached) bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for at := c.order.Front(); at != nil; {
		x := at.Value.(*cached)
		at = at.Next()
		if which(x) {
			c.remove(x)
		}
	}
}

func (c *cache) clear(site string) { c.drop(func(x *cached) bool { return x.site == site }) }

func (c *cache) usage(site string) (n int, used int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for at := c.order.Front(); at != nil; at = at.Next() {
		if x := at.Value.(*cached); x.site == site {
			n++
			used += x.size()
		}
	}
	return n, used
}

// CacheUsage 是某個網域存了幾個、用了多少。
func (f *Filter) CacheUsage(site string) (n int, used int64) { return f.cache.usage(site) }

// ClearCache 清空某個網域的快取。
func (f *Filter) ClearCache(site string) {
	f.cache.clear(site)
	go debug.FreeOSMemory()
}

// 為什麼沒有用存過的，寫在 Cache-Status，照 RFC 9211 的說法。
const (
	uriMiss  = "uri-miss"
	varyMiss = "vary-miss"
	asked    = "request" // 使用者按了 Ctrl+F5
	bypass   = "bypass"  // 這種請求不存
)

// keeper 送出回應的時候順便存起來。
type keeper struct {
	http.ResponseWriter
	cache *cache
	site  *site
	entry *cached
	asked http.Header // 瀏覽器送的，看它已經有哪一版
	why   string
	keep  bool
	mute  bool // 回 304，內容只存不送
	held  int  // 存好了才能送出的狀態碼。瀏覽器一收到 304 就結束了，先送的話會來不及收完內容
	wrote bool
	long  int64 // 伺服器說有多長
}

func (k *keeper) Unwrap() http.ResponseWriter { return k.ResponseWriter }

func (k *keeper) WriteHeader(code int) {
	if k.wrote || code < 200 {
		k.ResponseWriter.WriteHeader(code)
		return
	}
	k.wrote = true
	h := k.Header()
	status := "DevDomain; fwd=" + k.why
	if life := k.site.life(code, h); k.keep && life > 0 {
		k.entry.status, k.entry.header = code, h.Clone()
		k.entry.stored = time.Now()
		k.entry.until = k.entry.stored.Add(life)
		k.entry.vary = map[string]string{}
		for _, name := range words(h.Values("Vary")) {
			k.entry.vary[name] = joined(k.asked, name)
		}
		k.long = -1
		if n, err := strconv.ParseInt(h.Get("Content-Length"), 10, 64); err == nil {
			k.long = n
		}
		status += "; stored"
	} else {
		k.keep = false
	}
	h.Set("Cache-Status", status)
	if k.keep && code == http.StatusOK && notModified(k.asked, h) {
		k.mute = true
		k.held = trimmed(h)
		return
	}
	k.ResponseWriter.WriteHeader(code)
}

func (k *keeper) release() {
	if code := k.held; code != 0 {
		k.held = 0
		k.ResponseWriter.WriteHeader(code)
	}
}

// FlushError 還不能送的時候不要送，不然會變成 200。
func (k *keeper) FlushError() error {
	if k.held != 0 {
		return nil
	}
	return http.NewResponseController(k.ResponseWriter).Flush()
}

func (k *keeper) Write(p []byte) (int, error) {
	if !k.wrote {
		k.WriteHeader(http.StatusOK)
	}
	if k.keep {
		k.entry.body = append(k.entry.body, p...)
		if k.entry.size() > k.cache.biggest() { // 太大的會把其他的都擠掉
			k.keep, k.entry.body = false, nil
			k.release()
		} else if int64(len(k.entry.body)) == k.long {
			k.store() // 先存好再送最後一段，不然收完馬上再問一次會問到伺服器
		}
	}
	if k.mute {
		return len(p), nil
	}
	return k.ResponseWriter.Write(p)
}

func (c *cache) biggest() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.most / 10
}

// done 在回應好好送完之後呼叫。送到一半斷掉的走不到這裡。
func (k *keeper) done() {
	if k.keep && k.wrote && (k.long < 0 || k.long == int64(len(k.entry.body))) {
		k.store()
	}
	k.release()
}

func (k *keeper) store() {
	k.keep = false
	k.entry.body = slices.Clip(k.entry.body)
	k.cache.put(k.entry)
	k.release()
}

// caching 看這個請求要不要用快取。answered 是已經用存過的回答了。
func (f *Filter) caching(w http.ResponseWriter, r *http.Request, t *trip) (k *keeper, answered bool) {
	if t.site == nil || !t.site.Options.Cache || r.Header.Get("Upgrade") != "" || !(r.Method == http.MethodGet || r.Method == http.MethodHead) || !t.site.cachePaths.match(r.URL) {
		return nil, false
	}
	login := joined(r.Header, "Cookie") + "\n" + joined(r.Header, "Authorization")
	k = &keeper{ResponseWriter: w, cache: &f.cache, site: t.site, asked: r.Header.Clone(), why: bypass}
	wants := words(r.Header.Values("Cache-Control"))
	if (login != "\n" && !t.site.Options.CacheLogin) || r.Header.Get("Range") != "" || slices.Contains(wants, "no-store") {
		return k, false
	}
	key := strings.Join([]string{t.site.ID, r.Header.Get("X-Forwarded-Proto"), r.Host, r.URL.RequestURI()}, "\n")
	if login != "\n" { // 換一個人登入，不能看到前一個人的
		key += fmt.Sprintf("\n%x", sha256.Sum256([]byte(login)))
	}
	k.entry = &cached{key: key, site: t.site.ID, path: r.URL.Path}
	k.keep, k.why = r.Method == http.MethodGet, uriMiss
	if slices.Contains(wants, "no-cache") || slices.Contains(words(r.Header.Values("Pragma")), "no-cache") {
		k.why = asked
	} else if got, other := f.cache.find(key, r.Header); got != nil {
		f.note(t, func(x *record) { x.cache = "hit" })
		f.serveCached(w, r, t, got)
		return nil, true
	} else if other {
		k.why = varyMiss
	}
	// 瀏覽器說它有某一版時，伺服器可能只回 304。要拿到完整的才存得起來
	for _, name := range conditions {
		r.Header.Del(name)
	}
	t.plain = true
	return k, false
}

func (f *Filter) serveCached(w http.ResponseWriter, r *http.Request, t *trip, c *cached) {
	h := w.Header()
	for name, values := range c.header {
		h[name] = slices.Clone(values)
	}
	h.Set("Age", strconv.Itoa(int(time.Since(c.stored).Seconds())))
	h.Set("Cache-Status", fmt.Sprintf("DevDomain; hit; ttl=%d", int(time.Until(c.until).Seconds())))
	h.Set(control.ServedHeader, control.ByCache)
	if h.Get("Access-Control-Allow-Origin") != "" {
		t.allow(h, r) // 存的時候可能是另一個網域的頁面
	}
	if c.status == http.StatusOK && notModified(r.Header, h) {
		w.WriteHeader(trimmed(h))
		return
	}
	h.Set("Content-Length", strconv.Itoa(len(c.body)))
	w.WriteHeader(c.status)
	if r.Method != http.MethodHead {
		w.Write(c.body) // 瀏覽器已經斷線的話，寫不進去也沒關係
	}
}

// changed 是改了資料，相關的都不能再用：同一個網址、上一層和下一層的。
func (f *Filter) changed(t *trip, path string) {
	f.cache.drop(func(x *cached) bool {
		return x.site == t.site.ID && (x.path == path || strings.HasPrefix(x.path, path+"/") || strings.HasPrefix(path, x.path+"/"))
	})
}

// life 是一個回應可以存多久，0 是不能存。
func (s *site) life(status int, h http.Header) time.Duration {
	if !slices.Contains([]int{http.StatusOK, http.StatusMovedPermanently, http.StatusFound}, status) || h.Get("X-DevDomain-Page") != "" || strings.HasPrefix(h.Get("Content-Type"), "text/event-stream") {
		return 0
	}
	if slices.Contains(words(h.Values("Vary")), "*") || (h.Get("Set-Cookie") != "" && !s.Options.CacheLogin) {
		return 0
	}
	if !s.Options.CacheObey {
		return s.cacheFor
	}
	said := map[string]string{}
	for _, word := range words(h.Values("Cache-Control")) {
		name, value, _ := strings.Cut(word, "=")
		said[name] = strings.Trim(value, `"`)
	}
	for _, no := range []string{"no-store", "no-cache", "private"} {
		if _, ok := said[no]; ok {
			return 0
		}
	}
	for _, name := range []string{"s-maxage", "max-age"} {
		if value, ok := said[name]; ok {
			n, err := strconv.Atoi(value)
			if err != nil {
				return 0
			}
			return time.Duration(n) * time.Second
		}
	}
	if expires := h.Get("Expires"); expires != "" {
		at, err := http.ParseTime(expires)
		if err != nil { // 規定看不懂的當成已經過期
			return 0
		}
		return time.Until(at)
	}
	return s.cacheFor
}

// words 拆開用逗號隔開的標頭，統一成小寫。
func words(values []string) (out []string) {
	for _, one := range strings.Split(strings.Join(values, ","), ",") {
		if one = strings.ToLower(strings.TrimSpace(one)); one != "" {
			out = append(out, one)
		}
	}
	return out
}

// notModified 是瀏覽器已經有同一版了。
func notModified(asked, h http.Header) bool {
	if want := joined(asked, "If-None-Match"); want != "" {
		tag := strings.TrimPrefix(h.Get("Etag"), "W/")
		return tag != "" && slices.ContainsFunc(strings.Split(want, ","), func(one string) bool {
			one = strings.TrimSpace(one)
			return one == "*" || strings.TrimPrefix(one, "W/") == tag
		})
	}
	since, err := http.ParseTime(asked.Get("If-Modified-Since"))
	if err != nil {
		return false
	}
	at, err := http.ParseTime(h.Get("Last-Modified"))
	return err == nil && !at.After(since)
}

// trimmed 把標頭改成 304 的，沒有內容。
func trimmed(h http.Header) (status int) {
	for _, name := range []string{"Content-Length", "Content-Type", "Content-Encoding"} {
		delete(h, name)
	}
	return http.StatusNotModified
}

func headerSize(h http.Header) (n int64) {
	for name, values := range h {
		for _, v := range values {
			n += int64(len(name) + len(v) + 32)
		}
	}
	return n
}
