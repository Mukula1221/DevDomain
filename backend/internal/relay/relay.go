package relay

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/host/control"
)

const (
	checkEvery = 500 * time.Millisecond // 多久看一次設定有沒有改過。用指令改的，管理程式不會知道
	dialLimit  = 5 * time.Second
	retryHost  = time.Second // devdomain-host 不在時，多久再問一次
)

type key struct {
	site string
	port int
}

// Relay 替每個目標開 socket，跟著設定和伺服器有沒有開增加、減少。
type Relay struct {
	Dir    string                                   // socket 放在哪裡
	File   string                                   // 設定檔，改過就重新讀
	Load   func() (config.Config, error)            // 現在的設定
	Host   func(s config.Settings) *control.Client  // 怎麼跟 devdomain-host 說話
	Direct func(s config.Settings) (address string) // devdomain-host 不在時，直接連這台電腦的這個位址

	mu       sync.Mutex
	settings config.Settings
	doors    map[key]net.Listener
	open     map[int]bool // 哪幾個 port 有伺服器。nil 是不知道，全部當成有
	soon     map[key]bool // 正要換上的設定會用到，還沒寫進設定檔，先不要關
	until    time.Time
}

// stamp 改過設定檔就會不一樣，不用每次都讀整份。
func (r *Relay) stamp() string {
	info, err := os.Stat(r.File)
	if err != nil {
		return "none"
	}
	return info.ModTime().String() + strconv.FormatInt(info.Size(), 10)
}

// Needs 是要替哪些網域的哪些 port 開 socket。
func Needs(c config.Config) map[key]bool {
	out := map[key]bool{}
	for _, s := range c.Sites {
		if c.Paused || s.Paused {
			continue
		}
		for _, a := range s.Actions() {
			if !a.Relayed() {
				continue
			}
			for _, raw := range a.Active() {
				if t, err := config.ParseTarget(raw); err == nil && t.Local {
					out[key{s.ID, t.Port}] = true
				}
			}
		}
	}
	return out
}

// Wait 等管理程式把 next 新用到的 socket 開好。用指令改設定時，管理程式隔一下才會看到，先回來的話會有一瞬間連不到。
// 伺服器沒開的不會有 socket，所以最多等管理程式看完一輪。
func Wait(ctx context.Context, dir string, old, next config.Config) {
	ctx, cancel := context.WithTimeout(ctx, 2*checkEvery)
	defer cancel()
	before := Needs(old)
	for k := range Needs(next) {
		for !before[k] {
			if _, err := os.Stat(Socket(dir, k.site, k.port)); err == nil {
				break
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}
}

// has 是 all 裡面有沒有全部的 some。
func has(all, some map[key]bool) bool {
	for k := range some {
		if !all[k] {
			return false
		}
	}
	return true
}

func portsOf(needs map[key]bool) []int {
	seen := map[int]bool{}
	for k := range needs {
		seen[k.port] = true
	}
	return slices.Sorted(maps.Keys(seen))
}

// Prepare 先把 c 要用的 socket 開好，Caddy 換上新設定之後才連得到。
func (r *Relay) Prepare(ctx context.Context, c config.Config) error {
	needs := Needs(c)
	if len(needs) == 0 {
		return nil
	}
	if err := os.MkdirAll(r.Dir, 0o700); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	open, known := r.ask(ctx, c.Settings, portsOf(needs), nil)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.settings, r.soon, r.until = c.Settings, needs, time.Now().Add(time.Minute)
	var err error
	for k := range needs {
		if !known || slices.Contains(open, k.port) {
			err = errors.Join(err, r.add(k))
		}
	}
	return err
}

// ask 問 devdomain-host 哪幾個 port 有伺服器。給了 before，就等到不一樣才回答。
func (r *Relay) ask(ctx context.Context, s config.Settings, ports, before []int) (open []int, known bool) {
	host := r.Host(s)
	if host == nil {
		return nil, false
	}
	open, err := host.Listening(ctx, ports, before)
	return open, err == nil
}

// Run 一直執行到 ctx 結束。
func (r *Relay) Run(ctx context.Context) error {
	entries, err := os.ReadDir(r.Dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	r.mu.Lock()
	for _, e := range entries { // 上次沒有正常結束的話會留著，佔住名稱
		if site, port, ok := Parse(e.Name()); ok && r.doors[key{site, port}] == nil {
			os.Remove(filepath.Join(r.Dir, e.Name()))
		}
	}
	r.mu.Unlock()
	defer r.close()

	wake := make(chan struct{}, 1)
	stamp, needs, now := "", map[key]bool{}, watching{stop: func() {}}
	defer func() { now.stop() }()
	for {
		if latest := r.stamp(); latest != stamp {
			if c, err := r.Load(); err == nil { // 設定檔壞掉時照舊，Caddy 也還在用上次的
				stamp, needs = latest, Needs(c)
				r.mu.Lock()
				r.settings = c.Settings
				if has(needs, r.soon) { // 看到的可能是更早的那一次，正要換上的還沒寫進來
					r.soon = nil
				}
				r.mu.Unlock()
			}
		}
		if ports := portsOf(needs); !slices.Equal(ports, now.ports) {
			now.stop()
			inner, stop := context.WithCancel(ctx)
			now = watching{ports, stop}
			r.mu.Lock()
			r.open = nil // 新加的還沒問過，問到之前全部當成有
			r.mu.Unlock()
			if len(ports) > 0 {
				go r.watch(inner, ports, wake)
			}
		}
		r.sync(needs)
		select {
		case <-ctx.Done():
			return nil
		case <-wake:
		case <-time.After(checkEvery):
		}
	}
}

// watching 是正在跟著看哪些 port。
type watching struct {
	ports []int
	stop  context.CancelFunc
}

// watch 跟著 devdomain-host 說的，記住哪幾個 port 有伺服器。
func (r *Relay) watch(ctx context.Context, ports []int, wake chan<- struct{}) {
	var before []int
	for ctx.Err() == nil {
		r.mu.Lock()
		s := r.settings
		r.mu.Unlock()
		open, known := r.ask(ctx, s, ports, before)
		r.mu.Lock()
		if ctx.Err() != nil { // 已經換成看別的 port 了，舊的答案不能蓋過去
			r.mu.Unlock()
			return
		}
		r.open = nil
		if known {
			r.open = map[int]bool{}
			for _, port := range open {
				r.open[port] = true
			}
		}
		r.mu.Unlock()
		select {
		case wake <- struct{}{}:
		default:
		}
		before = open
		if before == nil && known {
			before = []int{} // 全部都沒開也是一種答案，下次要等到有變化
		}
		if !known {
			before = nil
			select {
			case <-ctx.Done():
			case <-time.After(retryHost):
			}
		}
	}
}

// sync 開少的、關多的。
func (r *Relay) sync(needs map[key]bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, l := range r.doors {
		if r.soon[k] && time.Now().Before(r.until) {
			continue
		}
		if !needs[k] || (r.open != nil && !r.open[k.port]) {
			l.Close() // 檔案會一起刪掉
			delete(r.doors, k)
		}
	}
	for k := range needs {
		if r.open == nil || r.open[k.port] {
			r.add(k) // 開不起來的話，下一輪再試
		}
	}
}

func (r *Relay) close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, l := range r.doors {
		l.Close()
		delete(r.doors, k)
	}
}

// add 開一個 socket。呼叫前要先拿到鎖。
func (r *Relay) add(k key) error {
	if r.doors[k] != nil {
		return nil
	}
	if err := os.MkdirAll(r.Dir, 0o700); err != nil {
		return err
	}
	file := Socket(r.Dir, k.site, k.port)
	os.Remove(file) // 沒有人在用的，不刪會說已經被佔用
	l, err := net.Listen("unix", file)
	if err != nil {
		return err
	}
	if r.doors == nil {
		r.doors = map[key]net.Listener{}
	}
	r.doors[k] = l
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go r.join(c, k.port)
		}
	}()
	return nil
}

func (r *Relay) join(c net.Conn, port int) {
	defer c.Close()
	r.mu.Lock()
	s := r.settings
	r.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), dialLimit)
	to, err := r.dial(ctx, s, port)
	cancel()
	if err != nil {
		return // Caddy 會看到斷線，再換下一個目標
	}
	defer to.Close()
	Join(c, to)
}

func (r *Relay) dial(ctx context.Context, s config.Settings, port int) (net.Conn, error) {
	if host := r.Host(s); host != nil {
		c, err := host.Tunnel(ctx, port)
		if err == nil || !errors.Is(err, control.ErrDown) {
			return c, err
		}
	}
	return (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(r.Direct(s), strconv.Itoa(port)))
}

// Join 把兩條連線接在一起，兩邊都說完才回來。
func Join(a, b net.Conn) {
	var wg sync.WaitGroup
	one := func(to, from net.Conn) {
		_, err := io.Copy(to, from)
		half, ok := to.(interface{ CloseWrite() error })
		if err != nil || !ok || half.CloseWrite() != nil { // 有一邊斷了，另一邊不會知道，要一起關
			a.Close()
			b.Close()
		}
	}
	wg.Go(func() { one(a, b) })
	wg.Go(func() { one(b, a) })
	wg.Wait()
}
