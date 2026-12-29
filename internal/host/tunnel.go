package host

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"

	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/scan"
	"devdomain/internal/relay"
	"devdomain/internal/reply"
	"devdomain/lang"
)

// listening 記住最近一次看到哪些 port 有人開。
type listening struct {
	mu    sync.Mutex
	open  map[int]bool
	own   map[int]bool  // 我們自己開的
	at    time.Time     // open 是什麼時候開始看的
	again chan struct{} // 下次更新時會關掉，叫醒在等的人
}

// set 記住從 at 開始看到的。定時看的那一次很晚才看完，不能蓋掉中間有人問到的新答案。
func (l *listening) set(sockets []scan.Socket, at time.Time) {
	open, own := map[int]bool{}, map[int]bool{}
	for _, s := range sockets {
		if s.PID == os.Getpid() { // 我們接手的平常 port 另外看，伺服器沒開時還是有人聽
			own[int(s.Addr.Port())] = true
		} else {
			open[int(s.Addr.Port())] = true
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if at.Before(l.at) {
		return
	}
	l.open, l.own, l.at = open, own, at
	if l.again != nil {
		close(l.again)
		l.again = nil
	}
}

func (l *listening) get() (open, own map[int]bool, again <-chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.again == nil {
		l.again = make(chan struct{})
	}
	return l.open, l.own, l.again
}

const (
	tryLimit  = 300 * time.Millisecond // 連這台電腦，有開的話馬上就會通
	tryClosed = 2 * time.Second
	tryOpen   = 10 * time.Second // 每試一次，對方的 log 可能會多一行，不要太常試
)

// unseen 是清單上看不到、但是連得到的 port。WSL 用鏡像網路時，container 對外開的 port 都是這樣。
// 在 Linux 上，別的使用者開的也看不到，例如 root 執行的 docker。
type unseen struct {
	mu   sync.Mutex
	last map[int]tried
}

type tried struct {
	open bool
	next time.Time // 什麼時候再試一次
}

// find 實際連一次看看哪些有開。剛試過的用上次的結果，again 是不管有沒有試過都再試一次。
func (u *unseen) find(ctx context.Context, ports []int, again bool, dial func(context.Context, int) (net.Conn, error)) map[int]bool {
	ctx, cancel := context.WithTimeout(ctx, tryLimit)
	defer cancel()
	out := map[int]bool{}
	var wg sync.WaitGroup
	u.mu.Lock()
	for _, port := range ports {
		if old := u.last[port]; !again && time.Now().Before(old.next) {
			out[port] = old.open
			continue
		}
		wg.Go(func() {
			c, err := dial(ctx, port)
			now := tried{err == nil, time.Now().Add(tryClosed)}
			if now.open {
				c.Close()
				now.next = time.Now().Add(tryOpen)
			}
			u.mu.Lock()
			defer u.mu.Unlock()
			if u.last == nil {
				u.last = map[int]tried{}
			}
			out[port], u.last[port] = now.open, now
		})
	}
	u.mu.Unlock()
	wg.Wait()
	return out
}

// watchPorts 回答哪幾個 port 有伺服器。對方說了上次的答案，就等到不一樣才回答。
func (a *agent) watchPorts(r *http.Request) (any, error) {
	var b control.Ports
	if err := reply.Read(r, &b); err != nil {
		return nil, err
	}
	if len(b.Ports) > maxReach {
		return nil, reply.Because(http.StatusUnprocessableEntity, lang.T("一次問太多"))
	}
	if !b.Wait { // 剛開起來的伺服器，定時看的那一次可能還沒看到
		at := time.Now()
		if sockets, err := scan.Sockets(); err == nil {
			a.listening.set(sockets, at)
		}
	}
	limit := time.NewTimer(control.WatchLimit)
	defer limit.Stop()
	for first := !b.Wait; ; first = false {
		open, own, again := a.listening.get()
		known := func(port int) bool {
			return open[port] || a.registry.Route(net.JoinHostPort("localhost", strconv.Itoa(port))).Kind == registry.Found
		}
		rest := slices.DeleteFunc(slices.Clone(b.Ports), func(port int) bool { return own[port] || known(port) })
		reached := a.unseen.find(r.Context(), rest, first, a.gate.Dial)
		out := control.Ports{Open: []int{}}
		for _, port := range b.Ports {
			if reached[port] || known(port) {
				out.Open = append(out.Open, port)
			}
		}
		if !b.Wait || !slices.Equal(out.Open, b.Open) {
			return out, nil
		}
		select {
		case <-r.Context().Done():
			return out, nil
		case <-a.ctx.Done():
			return out, nil
		case <-limit.C:
			return out, nil
		case <-again:
		}
	}
}

// tunnel 把連線接到這台電腦的某個 port。呼叫前要先確認過 token。
func (a *agent) tunnel(w http.ResponseWriter, r *http.Request) {
	host, text, _ := net.SplitHostPort(r.Host)
	port, err := strconv.Atoi(text)
	if err != nil || host != "localhost" || port < 1 || port > 65535 {
		http.Error(w, "DevDomain: "+r.Host, http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	to, err := a.gate.Dial(ctx, port)
	cancel()
	if err != nil {
		http.Error(w, "DevDomain: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer to.Close()
	c, early, err := http.NewResponseController(w).Hijack()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer c.Close()
	defer a.gate.Using(port)()
	if _, err := io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n"); err != nil {
		return
	}
	if n := early.Reader.Buffered(); n > 0 { // 對方沒有等回答就先送的
		if _, err := io.CopyN(to, early.Reader, int64(n)); err != nil {
			return
		}
	}
	relay.Join(c, to)
}
