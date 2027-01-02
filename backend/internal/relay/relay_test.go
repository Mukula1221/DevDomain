package relay

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/host/control"
)

func TestSocketName(t *testing.T) {
	name := Socket("/run/devdomain/to", "ab12cd34", 5173)
	if site, port, ok := Parse(name); !ok || site != "ab12cd34" || port != 5173 || name != "/run/devdomain/to/ab12cd34.5173.sock" {
		t.Errorf("得到 %s → %s %d %v", name, site, port, ok)
	}
	for _, bad := range []string{"", "a.sock", "a.b.sock", "/x/a.5173"} {
		if _, _, ok := Parse(bad); ok {
			t.Errorf("%q 不是我們的", bad)
		}
	}
}

// computer 是假的 devdomain-host：記得哪些 port 開著，把 CONNECT 接過去。
type computer struct {
	mu      sync.Mutex
	open    []int
	changed chan struct{}
	asked   int
}

func (c *computer) set(ports ...int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.open = ports
	close(c.changed)
	c.changed = make(chan struct{})
}

func (c *computer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get(control.TokenHeader) != "secret" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if r.Method == http.MethodConnect {
		to, err := net.Dial("tcp", strings.Replace(r.Host, "localhost", "127.0.0.1", 1))
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		conn, _, _ := http.NewResponseController(w).Hijack()
		io.WriteString(conn, "HTTP/1.1 200 OK\r\n\r\n")
		Join(conn, to)
		return
	}
	var b control.Ports
	json.NewDecoder(r.Body).Decode(&b)
	for {
		c.mu.Lock()
		out, changed := []int{}, c.changed
		c.asked++
		for _, p := range b.Ports {
			if slices.Contains(c.open, p) {
				out = append(out, p)
			}
		}
		c.mu.Unlock()
		if !b.Wait || !slices.Equal(out, b.Open) {
			json.NewEncoder(w).Encode(control.Ports{Open: out})
			return
		}
		select {
		case <-changed:
		case <-r.Context().Done():
			return
		}
	}
}

func portOf(t *testing.T, l net.Listener) int {
	t.Helper()
	return l.Addr().(*net.TCPAddr).Port
}

type setup struct {
	relay    *Relay
	computer *computer
	host     *httptest.Server
	file     string
	saved    chan struct{}
	mu       sync.Mutex
	config   config.Config
}

func (s *setup) save(t *testing.T, c config.Config) {
	t.Helper()
	config.Normalize(&c)
	s.mu.Lock()
	s.config = c
	s.mu.Unlock()
	if err := os.WriteFile(s.file, []byte(strconv.FormatInt(time.Now().UnixNano(), 10)+strings.Repeat("x", len(c.Sites))), 0o600); err != nil {
		t.Fatal(err)
	}
}

func start(t *testing.T) *setup {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("只在 container 裡用")
	}
	s := &setup{computer: &computer{changed: make(chan struct{})}, file: filepath.Join(t.TempDir(), "config.json"), config: config.Default()}
	s.host = httptest.NewServer(s.computer)
	t.Cleanup(s.host.Close)
	s.relay = &Relay{
		Dir: filepath.Join(t.TempDir(), "to"), File: s.file,
		Load: func() (config.Config, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.config.Clone(), nil },
		Host: func(config.Settings) *control.Client {
			return &control.Client{Address: s.host.Listener.Addr().String(), Token: "secret", HTTP: http.DefaultClient}
		},
		Direct: func(config.Settings) string { return "127.0.0.1" },
	}
	return s
}

func (s *setup) run(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.relay.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
		if left, _ := os.ReadDir(s.relay.Dir); len(left) > 0 {
			t.Errorf("結束時 socket 要收掉，還有 %v", left)
		}
	})
}

// 上一次改的設定，可能在下一個網域準備好之後才被看到。照著舊的整理，會把剛開好的關掉。
func TestLateChangeKeepsWhatIsPrepared(t *testing.T) {
	s := start(t)
	s.save(t, withSites())
	s.run(t)
	port := portOf(t, named(t, "甲"))
	s.computer.set(port, port+1)
	next := withSites(siteWith("ab12cd34", port, port+1))
	config.Normalize(&next)
	if err := s.relay.Prepare(t.Context(), next); err != nil {
		t.Fatal(err)
	}
	stays := func(when string) {
		t.Helper()
		for end := time.Now().Add(checkEvery + 300*time.Millisecond); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if s.says("ab12cd34", port) != "甲" {
				t.Fatalf("%s，socket 不能不見", when)
			}
		}
	}
	s.save(t, withSites(siteWith("ffff0000", 1)))
	stays("看到的是上一次的設定時")
	s.save(t, next)
	stays("換上新的設定之後")
	s.save(t, withSites())
	for end := time.Now().Add(3 * time.Second); s.says("ab12cd34", port) != ""; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("網域刪掉之後要收掉")
		}
	}
}

// 用指令改設定時，要等管理程式開好 socket 才能說好了。
func TestWaitForNewSockets(t *testing.T) {
	s := start(t)
	port := portOf(t, named(t, "甲"))
	s.computer.set(port)
	old, next := withSites(), withSites(siteWith("ab12cd34", port, port+1))
	config.Normalize(&next)
	s.save(t, old)
	s.run(t)
	s.save(t, next)
	at := time.Now()
	Wait(t.Context(), s.relay.Dir, old, next)
	if s.says("ab12cd34", port) != "甲" {
		t.Error("等完就要連得到")
	}
	if took := time.Since(at); took > 3*checkEvery {
		t.Errorf("有一個伺服器沒開，不能一直等，等了 %v", took)
	}
	at = time.Now()
	Wait(t.Context(), s.relay.Dir, next, next)
	if took := time.Since(at); took > 100*time.Millisecond {
		t.Errorf("沒有新的就不用等，等了 %v", took)
	}
}

func siteWith(id string, ports ...int) config.Site {
	s := config.NewSite()
	s.ID, s.Domains = id, []string{id}
	for _, p := range ports {
		s.Targets = append(s.Targets, "localhost:"+strconv.Itoa(p))
	}
	return s
}

func withSites(sites ...config.Site) config.Config {
	c := config.Default()
	c.Sites = sites
	return c
}

// says 連進 socket，問伺服器叫什麼名字。連不到是空白。
func (s *setup) says(site string, port int) string {
	c, err := net.DialTimeout("unix", Socket(s.relay.Dir, site, port), time.Second)
	if err != nil {
		return ""
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	fmt.Fprintln(c, "name?")
	line, _ := bufio.NewReader(c).ReadString('\n')
	return strings.TrimSpace(line)
}

// named 是會說自己名字的伺服器。
func named(t *testing.T, name string) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				if _, err := bufio.NewReader(c).ReadString('\n'); err == nil {
					fmt.Fprintln(c, name)
				}
			}()
		}
	}()
	return l
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("等不到%s", what)
		}
	}
}

func TestSocketsFollowTheServers(t *testing.T) {
	s := start(t)
	a, b := named(t, "a"), named(t, "b")
	pa, pb := portOf(t, a), portOf(t, b)
	s.computer.set(pa)
	s.save(t, withSites(siteWith("one", pa, pb), siteWith("alone", pa)))
	s.run(t)
	until(t, "a 接上", func() bool { return s.says("one", pa) == "a" })
	until(t, "沒開的不能有 socket", func() bool { _, err := os.Stat(Socket(s.relay.Dir, "one", pb)); return err != nil })
	if got := s.says("alone", pa); got != "" {
		t.Errorf("只有一個目標的不用 socket，得到 %q", got)
	}
	s.computer.set(pa, pb)
	until(t, "b 開了", func() bool { return s.says("one", pb) == "b" })
	s.computer.set(pb)
	until(t, "a 停了", func() bool { return s.says("one", pa) == "" })

	time.Sleep(200 * time.Millisecond)
	s.computer.mu.Lock()
	before := s.computer.asked
	s.computer.mu.Unlock()
	time.Sleep(time.Second)
	s.computer.mu.Lock()
	defer s.computer.mu.Unlock()
	if s.computer.asked != before {
		t.Errorf("沒有變化時不能一直問，一秒多了 %d 次", s.computer.asked-before)
	}
}

func TestSocketsFollowTheSettings(t *testing.T) {
	s := start(t)
	a, b := named(t, "a"), named(t, "b")
	pa, pb := portOf(t, a), portOf(t, b)
	s.computer.set(pa, pb)
	s.save(t, withSites())
	s.run(t)
	time.Sleep(50 * time.Millisecond)

	next := withSites(siteWith("one", pa, pb))
	config.Normalize(&next)
	if err := s.relay.Prepare(t.Context(), next); err != nil {
		t.Fatal(err)
	}
	if got := s.says("one", pa) + s.says("one", pb); got != "ab" {
		t.Fatalf("Prepare 回來就要能用，得到 %q", got)
	}
	time.Sleep(700 * time.Millisecond) // 還沒存檔，不能被收掉
	if got := s.says("one", pa); got != "a" {
		t.Errorf("還沒存檔也不能收掉，得到 %q", got)
	}
	s.save(t, next)
	time.Sleep(700 * time.Millisecond)
	if got := s.says("one", pb); got != "b" {
		t.Errorf("存檔之後要還在，得到 %q", got)
	}
	off := siteWith("one", pa, pb)
	off.Paused = true
	s.save(t, withSites(off, siteWith("two", pa, pb)))
	until(t, "暫停的收掉，新的接上", func() bool { return s.says("one", pa) == "" && s.says("two", pa) == "a" })
}

// 沒有 devdomain-host 時照舊直接連，不能整個網域都不通。
func TestWithoutTheHostProgram(t *testing.T) {
	s := start(t)
	a, b := named(t, "a"), named(t, "b")
	pa, pb := portOf(t, a), portOf(t, b)
	s.computer.set(pa, pb)
	s.save(t, withSites(siteWith("one", pa, pb)))
	s.run(t)
	until(t, "接上", func() bool { return s.says("one", pa) == "a" })
	s.host.CloseClientConnections()
	s.host.Close()
	until(t, "直接連", func() bool { return s.says("one", pa) == "a" && s.says("one", pb) == "b" })
}

// 兩邊各自說完才關，大的內容不能少。
func TestJoinDeliversEverything(t *testing.T) {
	pair := func() (net.Conn, net.Conn) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		a, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		b, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		return a, b
	}
	client, inside := pair()
	outside, server := pair()
	done := make(chan struct{})
	go func() { Join(inside, outside); inside.Close(); outside.Close(); close(done) }()
	const size = 5 << 20
	go func() {
		n, _ := io.Copy(io.Discard, server) // 對方說完了，這邊還要能回答
		fmt.Fprint(server, n)
		server.Close()
	}()
	go func() { client.Write(make([]byte, size)); client.(*net.TCPConn).CloseWrite() }()
	client.SetDeadline(time.Now().Add(10 * time.Second))
	if b, err := io.ReadAll(client); err != nil || string(b) != strconv.Itoa(size) {
		t.Errorf("得到 %s %v", b, err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("兩邊都說完了，要結束")
	}
}
