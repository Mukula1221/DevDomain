package filter

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"devdomain/internal/host/control"
)

// recorder 送出回應的時候順便記下來。
type recorder struct {
	http.ResponseWriter
	records *records
	rec     *record
	wrote   bool
}

// Unwrap 讓 Flush 和 Hijack 找得到原本的。
func (w *recorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *recorder) WriteHeader(code int) {
	if !w.wrote && code >= 200 { // 100 多的是提早給的提示，後面還有真正的回應
		w.wrote = true
		w.records.answered(w.rec, code, w.Header())
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *recorder) Write(p []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	w.records.add(w.rec, reply, p) // 先寫進檔案再給瀏覽器，當掉時才不會少
	return w.ResponseWriter.Write(p)
}

// finish 在最後呼叫。aborted 是送到一半斷掉。
func (w *recorder) finish(r *http.Request, aborted bool) {
	trailers := http.Header{}
	for _, name := range strings.FieldsFunc(strings.Join(w.Header()["Trailer"], ","), func(c rune) bool { return c == ',' || c == ' ' }) {
		if v := w.Header().Values(name); len(v) > 0 {
			trailers[http.CanonicalHeaderKey(name)] = v
		}
	}
	for name, v := range w.Header() {
		if rest, ok := strings.CutPrefix(name, http.TrailerPrefix); ok {
			trailers[rest] = v
		}
	}
	w.records.end(w.rec, func(x *record) {
		x.ended, x.trailers = time.Now(), trailers
		switch {
		case x.broken != "":
		case x.status == 0 || (aborted && r.Context().Err() != nil):
			x.broken = Gone
		case aborted:
			x.broken = Broken
		}
	})
}

// answered 是開始回應了。
func (s *records) answered(r *record, status int, h http.Header) {
	h = h.Clone()
	served, _ := control.ParseServed(h.Get(control.ServedHeader))
	h.Del(control.ServedHeader) // 畫面上另外寫，不用再列一次
	s.update(r, func(r *record) {
		r.status, r.replied, r.answered, r.served = status, h, time.Now(), served
	})
	s.write(r)
}

// early 不等有人來讀，先收下很小的內容。伺服器不看內容就回答時（例如還沒登入），才看得到瀏覽器送了什麼。
//
// 原本的內容只有這裡在讀，後面的都從收下來的讀，順序不會亂。
type early struct {
	io.Closer
	done chan struct{} // 收完了，或不會再有了

	mu   sync.Mutex
	more sync.Cond
	data []byte
	err  error
}

func readEarly(from io.ReadCloser) *early {
	e := &early{Closer: from, done: make(chan struct{})}
	e.more.L = &e.mu
	go func() {
		defer close(e.done)
		buf := make([]byte, 4<<10)
		for {
			n, err := from.Read(buf)
			e.mu.Lock()
			e.data, e.err = append(e.data, buf[:n]...), err
			e.more.Broadcast()
			e.mu.Unlock()
			if err != nil { // 沒有收完就結束的，伺服器會把內容關掉，這裡也會得到錯誤
				return
			}
		}
	}()
	return e
}

func (e *early) Read(p []byte) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for len(e.data) == 0 && e.err == nil {
		e.more.Wait()
	}
	if len(e.data) == 0 {
		return 0, e.err
	}
	n := copy(p, e.data)
	e.data = e.data[n:]
	return n, nil
}

// 已經回答完了，最多再等內容多久。內容通常早就到了，只有瀏覽器還沒送完時才會等到底。
// 太短的話，電腦很忙時已經到了的也來不及讀，會記成空的。伺服器斷線的要馬上讓瀏覽器知道，不能等那麼久。
const (
	settleLimit = time.Second
	brokenLimit = 100 * time.Millisecond
)

// settle 回傳有沒有收完。
func (e *early) settle(ctx context.Context, limit time.Duration) bool {
	select {
	case <-e.done:
		return true
	case <-ctx.Done():
	case <-time.After(limit):
	}
	return false
}

// listener 讀請求的內容時順便記下來。
type listener struct {
	io.ReadCloser
	records *records
	rec     *record
}

func (l *listener) Read(p []byte) (int, error) {
	n, err := l.ReadCloser.Read(p)
	l.records.add(l.rec, ask, p[:n])
	return n, err
}
