package filter

import (
	"math"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/cors"
	"devdomain/internal/host/control"
	"devdomain/lang"
)

// limiter 記著每個來源什麼時候來過。
type limiter struct {
	count      int
	per        time.Duration
	by, header string
	paths      paths

	mu   sync.Mutex
	seen map[string][]time.Time
}

// mostKeys 是最多記幾個來源。照標頭算的時候，每次都可能是新的內容。
const mostKeys = 10_000

func newLimiter(o config.Options) *limiter {
	if !o.Limit {
		return nil
	}
	return &limiter{count: o.LimitCount, per: length(o.LimitPer), by: o.LimitBy, header: o.LimitHeader, paths: newPaths(o.LimitPaths)}
}

func (l *limiter) key(r *http.Request) string {
	switch l.by {
	case config.LimitIP:
		return r.Header.Get("X-Forwarded-For")
	case config.LimitHeader:
		return r.Header.Get(l.header)
	}
	return ""
}

// take 用掉一次。超過的話回傳還要等多久。
func (l *limiter) take(key string, now time.Time) (wait time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.seen == nil {
		l.seen = map[string][]time.Time{}
	}
	start := now.Add(-l.per)
	times := slices.DeleteFunc(l.seen[key], func(t time.Time) bool { return !t.After(start) })
	if len(times) >= l.count {
		l.seen[key] = times
		return times[0].Sub(start)
	}
	if len(l.seen) >= mostKeys {
		l.forget(start)
	}
	l.seen[key] = append(times, now)
	return 0
}

// forget 丟掉已經過時的。還是太多的話，隨便丟掉一半。
func (l *limiter) forget(start time.Time) {
	for key, times := range l.seen {
		if !times[len(times)-1].After(start) {
			delete(l.seen, key)
		}
	}
	for key := range l.seen {
		if len(l.seen) <= mostKeys/2 {
			return
		}
		delete(l.seen, key)
	}
}

// admit 看次數有沒有超過。超過的話已經回答了，回傳 false。
func (f *Filter) admit(w http.ResponseWriter, r *http.Request, t *trip) bool {
	if t.site == nil || t.site.limiter == nil || !t.site.limiter.paths.match(r.URL) || cors.Asking(r) { // 事前詢問是瀏覽器自己多送的，不算
		return true
	}
	wait := t.site.limiter.take(t.site.limiter.key(r), time.Now())
	if wait <= 0 {
		return true
	}
	seconds := strconv.Itoa(int(math.Ceil(wait.Seconds())))
	w.Header().Set("Retry-After", seconds)
	w.Header().Set("Access-Control-Expose-Headers", "Retry-After") // 別的網域的頁面才讀得到要等多久
	f.answer(w, r, t, control.ByLimit, http.StatusTooManyRequests, lang.T("已超過次數上限，請於{time}後重試", config.Amount(seconds+"s")))
	return false
}
