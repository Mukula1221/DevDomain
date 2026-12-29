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
	at    time.Time     // open 是什麼時候開始看的
	again chan struct{} // 下次更新時會關掉，叫醒在等的人
}

// set 記住從 at 開始看到的。定時看的那一次很晚才看完，不能蓋掉中間有人問到的新答案。
func (l *listening) set(sockets []scan.Socket, at time.Time) {
	open := map[int]bool{}
	for _, s := range sockets {
		if s.PID != os.Getpid() { // 我們接手的平常 port 另外看，伺服器沒開時還是有人聽
			open[int(s.Addr.Port())] = true
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if at.Before(l.at) {
		return
	}
	l.open, l.at = open, at
	if l.again != nil {
		close(l.again)
		l.again = nil
	}
}

func (l *listening) get() (open map[int]bool, again <-chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.again == nil {
		l.again = make(chan struct{})
	}
	return l.open, l.again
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
	for {
		open, again := a.listening.get()
		out := control.Ports{Open: []int{}}
		for _, port := range b.Ports {
			if open[port] || a.registry.Route(net.JoinHostPort("localhost", strconv.Itoa(port))).Kind == registry.Found {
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
