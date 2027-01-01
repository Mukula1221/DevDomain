// Package bench 對自己的網域送很多請求，算出每秒幾次、花多久。
package bench

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"devdomain/internal/stats"
)

// Plan 是要怎麼量。
type Plan struct {
	URL     string  `json:"url"` // 遮過密碼的，給人看
	Host    string  `json:"host"`
	Path    string  `json:"path"`
	Method  string  `json:"method"`
	Clients int     `json:"clients"` // 同時幾個人
	Seconds float64 `json:"seconds"` // 最久送多久，0 是一直送到有人按停止
	Count   int     `json:"count"`   // 送幾次就好，0 是只看時間
	Rate    int     `json:"rate"`    // 每秒幾次，0 是收到回應就送下一次
	Body    int     `json:"body"`    // 送出去的內容有幾個 byte
}

// Comparable 是量法一樣、可以互相比的。
func (p Plan) Comparable(x Plan) bool {
	p.URL, x.URL = "", "" // 換了 port 也可以比
	p.Seconds, x.Seconds, p.Count, x.Count = 0, 0, 0, 0
	return p == x
}

// Way 是怎麼送。
type Way struct {
	Address string      // 一律連到這裡，不管網域是什麼
	URL     string      // 真的要送的網址
	TLS     *tls.Config // 用 https 時才看
	HTTP2   bool
	Header  http.Header
	Body    string
	Timeout time.Duration // 一次最多等多久
}

// 為什麼結束。空白是照計畫送完。
const (
	Stopped = "stopped" // 使用者停的
	Silent  = "silent"  // 一直沒有回應
	Away    = "away"    // 會送到公開的網站
)

// patience 是連續幾次沒有回應就停。
const patience = 100

// Result 是量出來的。花費都是毫秒，沒有收到回應的不算在裡面。
type Result struct {
	ID string    `json:"id"`
	At time.Time `json:"at"`
	Plan
	Target    string           `json:"target"` // 接到哪裡，不是轉出去的是空白
	Ended     string           `json:"ended"`
	Took      float64          `json:"took"` // 實際量了幾秒
	Sent      int64            `json:"sent"` // 有結果的，包含沒有回應的
	PerSecond float64          `json:"perSecond"`
	Codes     map[int]int64    `json:"codes"`  // 每個狀態碼各幾次
	Errors    map[string]int64 `json:"errors"` // 沒有收到回應的，照原因各幾次
	Late      int64            `json:"late"`   // 指定每秒幾次時，到最後都來不及送的
	Bytes     int64            `json:"bytes"`
	Average   float64          `json:"average"`
	Fastest   float64          `json:"fastest"`
	Slowest   float64          `json:"slowest"`
	P50       *float64         `json:"p50"`
	P95       *float64         `json:"p95"`
	P99       *float64         `json:"p99"`
	Buckets   []stats.Bucket   `json:"buckets"`
}

// Failed 是有問題的有幾次：4xx、5xx 和沒有回應。
func (r Result) Failed() (n int64) {
	for code, times := range r.Codes {
		if code >= 400 {
			n += times
		}
	}
	for _, times := range r.Errors {
		n += times
	}
	return n
}

// Live 是量到哪裡了，量的時候別人也可以讀。
type Live struct {
	began        atomic.Int64
	sent, failed atomic.Int64
}

type Progress struct {
	Seconds float64 `json:"seconds"` // 已經量了多久
	Sent    int64   `json:"sent"`
	Failed  int64   `json:"failed"`
}

func (l *Live) Progress() Progress {
	p := Progress{Sent: l.sent.Load(), Failed: l.failed.Load()}
	if began := l.began.Load(); began > 0 {
		p.Seconds = time.Since(time.Unix(0, began)).Seconds()
	}
	return p
}

// 沒有收到回應的原因。
const (
	timedOut = "timeout"
	cut      = "closed" // 斷線或連不到
)

// Answer 是一次請求的結果。Status 是 0 代表沒有收到回應。
type Answer struct {
	Status int
	Header http.Header
	Why    error

	bytes int64
}

// client 是一個人。每個人用自己的一條連線，跟 wrk 和 hey 一樣。
func (w Way) client() *http.Client {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(!w.HTTP2)
	protocols.SetHTTP2(w.HTTP2)
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			Protocols: protocols, TLSClientConfig: w.TLS, MaxConnsPerHost: 1, DisableCompression: true, // 壓縮過的不用解開，省下來的 CPU 留給伺服器
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, w.Address)
			},
		},
	}
}

func (w Way) ask(ctx context.Context, client *http.Client, method string) (a Answer) {
	ctx, cancel := context.WithTimeout(ctx, w.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, w.URL, strings.NewReader(w.Body))
	if err != nil {
		return Answer{Why: err}
	}
	maps.Copy(req.Header, w.Header)
	res, err := client.Do(req)
	if err != nil {
		return Answer{Why: err}
	}
	defer res.Body.Close()
	n, err := io.Copy(io.Discard, res.Body)
	if err != nil { // 傳到一半斷掉，跟沒有回應一樣
		return Answer{Why: err}
	}
	return Answer{Status: res.StatusCode, Header: res.Header, bytes: n}
}

// Try 先送一次看看。
func (w Way) Try(ctx context.Context, method string) Answer {
	c := w.client()
	defer c.CloseIdleConnections()
	return w.ask(ctx, c, method)
}

// tally 是一個人送的加總。各算各的，最後才合起來，量的時候不用搶同一份。
type tally struct {
	codes         map[int]int64
	errors        map[string]int64
	times         stats.Times
	sum           float64
	low, high     float64
	answered, all int64
	bytes         int64
	last          time.Time
}

func (t *tally) add(a Answer, took time.Duration) {
	t.all++
	if a.Status == 0 {
		var slow net.Error
		if errors.As(a.Why, &slow) && slow.Timeout() {
			t.errors[timedOut]++
		} else {
			t.errors[cut]++
		}
		return
	}
	ms := float64(took) / float64(time.Millisecond)
	if t.answered == 0 || ms < t.low {
		t.low = ms
	}
	t.high = max(t.high, ms)
	t.sum += ms
	t.answered++
	t.bytes += a.bytes
	t.codes[a.Status]++
	t.times.Add(ms)
}

func (t *tally) merge(x *tally) {
	if x.answered > 0 && (t.answered == 0 || x.low < t.low) {
		t.low = x.low
	}
	t.high = max(t.high, x.high)
	t.sum, t.answered, t.all, t.bytes = t.sum+x.sum, t.answered+x.answered, t.all+x.all, t.bytes+x.bytes
	for code, n := range x.codes {
		t.codes[code] += n
	}
	for why, n := range x.errors {
		t.errors[why] += n
	}
	t.times.Merge(x.times)
	if x.last.After(t.last) {
		t.last = x.last
	}
}

func newTally() *tally { return &tally{codes: map[int]int64{}, errors: map[string]int64{}} }

type ending string

func (e ending) Error() string { return string(e) }

// Run 照計畫送，直到送完、時間到，或 ctx 結束。
// judge 看每一次的回應：lost 是其實沒有接到伺服器，away 是送到不能量的地方，要馬上停。
func (w Way) Run(ctx context.Context, p Plan, live *Live, judge func(Answer) (lost, away bool)) Result {
	inside, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	began := time.Now()
	live.began.Store(began.UnixNano())
	end := began.Add(time.Duration(p.Seconds * float64(time.Second)))
	over := func(at time.Time) bool { return p.Seconds > 0 && !at.Before(end) }
	var gap time.Duration
	if p.Rate > 0 {
		gap = time.Second / time.Duration(p.Rate)
	}
	var tickets, silent atomic.Int64
	all, lock := newTally(), sync.Mutex{}
	one := func() {
		client, mine := w.client(), newTally()
		defer func() {
			client.CloseIdleConnections()
			lock.Lock()
			defer lock.Unlock()
			all.merge(mine)
		}()
		for {
			ticket := tickets.Add(1) - 1
			if p.Count > 0 && ticket >= int64(p.Count) {
				return
			}
			from := time.Now()
			if gap > 0 { // 從應該送的時間算起。前面的卡住、輪到的時候已經晚了，也要算進去
				if from = began.Add(time.Duration(ticket) * gap); over(from) || !sleep(inside, time.Until(from)) {
					return
				}
			}
			if inside.Err() != nil || over(time.Now()) {
				return
			}
			a := w.ask(inside, client, p.Method)
			if inside.Err() != nil && a.Status == 0 {
				return // 送到一半被停掉的，不能算是伺服器的問題
			}
			now := time.Now()
			mine.add(a, now.Sub(from))
			mine.last = now
			lost, away := a.Status == 0, false
			if !lost {
				lost, away = judge(a)
			}
			live.sent.Add(1)
			if a.Status == 0 || a.Status >= 400 {
				live.failed.Add(1)
			}
			switch {
			case away:
				stop(ending(Away))
			case !lost:
				silent.Store(0)
			case silent.Add(1) >= patience:
				stop(ending(Silent))
			}
		}
	}
	var group sync.WaitGroup
	for range p.Clients {
		group.Go(one)
	}
	group.Wait()

	r := Result{At: began, Plan: p, Sent: all.all, Codes: all.codes, Errors: all.errors, Bytes: all.bytes, Fastest: all.low, Slowest: all.high, Buckets: all.times.Buckets()}
	r.P50, r.P95, r.P99 = all.times.Quantile(0.5), all.times.Quantile(0.95), all.times.Quantile(0.99)
	var why ending
	switch {
	case errors.As(context.Cause(inside), &why):
		r.Ended = string(why)
	case ctx.Err() != nil && (p.Seconds > 0 || p.Count > 0): // 不限時間的，本來就是有人按停止才結束
		r.Ended = Stopped
	}
	if all.answered > 0 {
		r.Average = all.sum / float64(all.answered)
		for _, p := range []*float64{r.P50, r.P95, r.P99} { // 用區間估的，不能比最慢的還慢
			*p = min(max(*p, r.Fastest), r.Slowest)
		}
	}
	if all.all > 0 {
		r.Took = all.last.Sub(began).Seconds()
		r.PerSecond = float64(all.all) / r.Took
	}
	if gap > 0 && r.Ended == "" {
		planned := int64((end.Sub(began) + gap - 1) / gap)
		if p.Count > 0 && (p.Seconds == 0 || int64(p.Count) < planned) {
			planned = int64(p.Count)
		}
		r.Late = max(0, planned-all.all)
	}
	return r
}

// sleep 等一段時間，中間 ctx 結束就回傳 false。
func sleep(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// newID 是照時間排的編號。
func newID(at time.Time) string { return strconv.FormatInt(at.UnixMicro(), 36) }
