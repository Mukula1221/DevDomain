package filter

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"sync"
	"syscall"
	"time"
)

// replayable 是每個請求的內容留著前面多少，重新載入設定的那一瞬間才能重送。
const replayable = 64 << 10

// forwarder 把請求送到 Caddy 的內層。
//
// 改設定時 Caddy 會換一批新的 server，舊的把手上的做完就結束。用 HTTP/1.1 的話，剛好在那一瞬間連上去的會直接斷掉，
// 不知道伺服器有沒有收到，所以不能重送。HTTP/2 會明確說「這個請求我沒有處理」，Go 就會自己換一條連線再送一次。
type forwarder struct {
	shared *http.Transport
	own    *http.Transport // 每個請求自己一條連線
	old    *http.Transport // HTTP/1.1，WebSocket 只能用這個升級
}

func newForwarder(socket string) *forwarder {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) { return dialInner(ctx, socket) }
	make := func(change func(*http.Transport)) *http.Transport {
		protocols := new(http.Protocols)
		protocols.SetUnencryptedHTTP2(true)
		t := &http.Transport{DialContext: dial, DisableCompression: true, Protocols: protocols}
		change(t)
		return t
	}
	return &forwarder{
		shared: make(func(*http.Transport) {}),
		own:    make(func(t *http.Transport) { t.DisableKeepAlives = true }),
		old:    make(func(t *http.Transport) { t.DisableKeepAlives, t.Protocols = true, nil }),
	}
}

func (f *forwarder) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Header.Get("Upgrade") != "" {
		return f.upgrade(r)
	}
	if r.Body == nil || r.Body == http.NoBody {
		return f.shared.RoundTrip(r)
	}
	big := r.ContentLength < 0 || r.ContentLength > replayable
	r = rewindable(r)
	if big {
		// 一條連線上，還沒讀走的內容最多 1 MB。伺服器停在中斷點時，一個大的上傳會把其他請求也卡住
		return f.own.RoundTrip(r)
	}
	return f.shared.RoundTrip(r)
}

// upgrade 連 WebSocket。沒有內容，升級之前斷掉就再試一次。
func (f *forwarder) upgrade(r *http.Request) (*http.Response, error) {
	for tries := 1; ; tries++ {
		res, err := f.old.RoundTrip(r)
		if err == nil || tries == 3 || r.Context().Err() != nil || r.ContentLength != 0 {
			return res, err
		}
	}
}

// dialInner 連到內層。剛打開功能的那一瞬間，內層可能還沒開好。
func dialInner(ctx context.Context, socket string) (net.Conn, error) {
	var d net.Dialer
	for wait := time.Millisecond; ; wait *= 2 {
		c, err := d.DialContext(ctx, "unix", socket)
		if err == nil || wait > 500*time.Millisecond || !(errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED)) {
			return c, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
}

// rewindable 讓請求的內容可以從頭再讀一次。讀超過 replayable 之後就不行了。
func rewindable(r *http.Request) *http.Request {
	k := &kept{from: r.Body}
	k.more.L = &k.mu
	out := *r
	out.Body = &rewound{k: k}
	out.GetBody = func() (io.ReadCloser, error) {
		k.mu.Lock()
		defer k.mu.Unlock()
		if k.start > 0 {
			return nil, errTooLong
		}
		return &rewound{k: k}, nil
	}
	return &out
}

var errTooLong = errors.New("request body is too long to send again")

// kept 從原本的內容往下讀，留著開頭的一段。
//
// 讀的時候另外開一個 goroutine 等。伺服器先回答、不收剩下的內容時，正在等的要能馬上停下來，
// 不然瀏覽器還沒送完之前，回應的結尾都送不出去。gRPC 的伺服器先回錯誤就是這樣。
type kept struct {
	mu      sync.Mutex
	more    sync.Cond // 有新的內容，或不用再等了
	from    io.Reader
	buf     []byte
	data    []byte
	start   int // data 的開頭是整個內容的第幾個 byte
	err     error
	reading bool
}

func (k *kept) fill() {
	if k.buf == nil {
		k.buf = make([]byte, 32<<10)
	}
	n, err := k.from.Read(k.buf)
	k.mu.Lock()
	defer k.mu.Unlock()
	k.data = append(k.data, k.buf[:n]...)
	k.err, k.reading = err, false
	k.more.Broadcast()
}

// rewound 從頭讀 kept。
type rewound struct {
	k      *kept
	at     int
	closed bool
}

func (r *rewound) Read(p []byte) (int, error) {
	k := r.k
	k.mu.Lock()
	defer k.mu.Unlock()
	for {
		switch {
		case r.closed:
			return 0, io.ErrClosedPipe
		case r.at < k.start+len(k.data):
			n := copy(p, k.data[r.at-k.start:])
			if r.at += n; r.at > replayable { // 不會再從頭讀了，讀過的不用留
				k.data = append(k.data[:0], k.data[r.at-k.start:]...)
				k.start = r.at
			}
			return n, nil
		case k.err != nil:
			return 0, k.err
		}
		if !k.reading {
			k.reading = true
			go k.fill()
		}
		k.more.Wait()
	}
}

// Close 不關掉原本的內容，那是伺服器的事，換一條連線時也還要用。
func (r *rewound) Close() error {
	r.k.mu.Lock()
	defer r.k.mu.Unlock()
	r.closed = true
	r.k.more.Broadcast()
	return nil
}
