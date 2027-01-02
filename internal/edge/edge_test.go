package edge

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"net/netip"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/testkit/freeport"
	"devdomain/lang"
)

type kit struct {
	t    *testing.T
	e    *Edge
	plan Plan
}

// open 開一個 Edge。edit 可以換掉環境，例如假的 ssh。
func open(t *testing.T, edit ...func(*Options)) *kit {
	t.Helper()
	o := Options{Dir: t.TempDir(), Listen: []string{"127.0.0.1", "::1"}, Retry: 50 * time.Millisecond}
	for _, f := range edit {
		f(&o)
	}
	e, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return &kit{t: t, e: e, plan: Plan{Recent: 50, Grace: "2s"}}
}

// add 加一筆轉送，回傳要連的位址。
func (k *kit) add(id string, edit func(*config.Forward), targets ...string) string {
	k.t.Helper()
	f := config.NewForward()
	f.ID, f.Port, f.Targets = id, freeport.Pick(k.t), targets
	if edit != nil {
		edit(&f)
	}
	k.plan.Forwards = append(slices.DeleteFunc(slices.Clone(k.plan.Forwards), func(x config.Forward) bool { return x.ID == id }), f)
	k.apply()
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(f.Port))
}

// portIn 是位址裡的 port。
func portIn(address string) int {
	_, port, _ := net.SplitHostPort(address)
	n, _ := strconv.Atoi(port)
	return n
}

func (k *kit) apply() {
	k.t.Helper()
	if err := k.e.Apply(k.plan); err != nil {
		k.t.Fatal(err)
	}
}

// edit 改其中一筆的設定。
func (k *kit) edit(id string, change func(*config.Forward)) {
	k.t.Helper()
	k.plan.Forwards = slices.Clone(k.plan.Forwards)
	change(&k.plan.Forwards[slices.IndexFunc(k.plan.Forwards, func(f config.Forward) bool { return f.ID == id })])
	k.apply()
}

func (k *kit) detail(id string) Detail {
	k.t.Helper()
	d, ok := k.e.Forward(id)
	if !ok {
		k.t.Fatalf("沒有 %s", id)
	}
	return d
}

func (k *kit) until(what string, ok func() bool) {
	k.t.Helper()
	until(k.t, what, ok)
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("等不到%s", what)
}

// server 開一個 TCP 伺服器，每條連線交給 serve。
func server(t testing.TB, serve func(*net.TCPConn)) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var open sync.Map
	t.Cleanup(func() {
		l.Close()
		open.Range(func(c, _ any) bool { c.(net.Conn).Close(); return true })
	})
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			open.Store(c, true)
			go func() {
				defer func() { c.Close(); open.Delete(c) }()
				serve(c.(*net.TCPConn))
			}()
		}
	}()
	return l.Addr().String()
}

// named 收到什麼就在前面加上名稱送回去，一直到對方講完。
func named(t testing.TB, name string) string {
	return server(t, func(c *net.TCPConn) {
		b, _ := io.ReadAll(c)
		fmt.Fprintf(c, "%s:%s", name, b)
	})
}

// closedPort 是沒有人在聽的位址。
func closedPort(t testing.TB) string {
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(freeport.Pick(t)))
}

func dial(t testing.TB, addr string) *net.TCPConn {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(10 * time.Second))
	return c.(*net.TCPConn)
}

// ask 送出文字、說講完了，再讀完整的回答。
func ask(t testing.TB, addr, text string) string {
	t.Helper()
	c := dial(t, addr)
	defer c.Close()
	io.WriteString(c, text)
	c.CloseWrite()
	b, err := io.ReadAll(c)
	if err != nil {
		t.Fatalf("讀回答時出錯：%v", err)
	}
	return string(b)
}

// 有些程式送完就說「我講完了」，然後等回答。整條切斷的話，回答就收不到。
func TestHalfClose(t *testing.T) {
	k := open(t)
	at := k.add("a", nil, named(t, "db"))
	if got := ask(t, at, "select 1"); got != "db:select 1" {
		t.Errorf("得到 %q", got)
	}
	k.until("記下這條連線", func() bool { d := k.detail("a"); return len(d.Recent) == 1 && !d.Recent[0].Open })
	d := k.detail("a")
	r := d.Recent[0]
	if d.State != Listening || d.Total != 1 || d.Conns != 0 || d.Sent != 8 || d.Received != 11 || r.Sent != 8 || r.Received != 11 || r.Bad || r.End == "" {
		t.Errorf("統計不對：%+v", d)
	}
	if _, err := netip.ParseAddrPort(r.From); err != nil || r.To != k.plan.Forwards[0].Targets[0] {
		t.Errorf("來源和目標不對：%+v", r)
	}
	if len(d.Targets) != 1 || d.Targets[0].State != "ok" {
		t.Errorf("連過就知道目標正常：%+v", d.Targets)
	}
}

// 存設定時會開 port，定時檢查的也會。兩邊剛好一起開時，不能把自己當成佔用的人。
func TestOpeningTwiceIsNotBusy(t *testing.T) {
	k := open(t, func(o *Options) { o.Retry = time.Hour })
	k.add("a", nil, named(t, "db"))
	k.receive()
	f, p := k.e.all()[0], k.e.post
	for _, x := range []struct {
		name         string
		shut, listen func()
		state        func() (state, why string)
	}{
		{"轉送", f.shut, f.listen, func() (string, string) { s := f.status(); return s.State, s.Why }},
		{"收信", p.shut, p.listen, func() (string, string) { s := p.state(); return s.State, s.Why }},
	} {
		t.Run(x.name, func(t *testing.T) {
			for range 30 {
				x.shut()
				var wait sync.WaitGroup
				for range 4 {
					wait.Go(func() {
						x.listen()
						if state, why := x.state(); state != Listening {
							t.Errorf("得到 %s %s", state, why)
						}
					})
				}
				wait.Wait()
				if t.Failed() {
					return
				}
			}
		})
	}
}

// 反過來，目標先講完，來源還有話要說。
func TestHalfCloseFromTarget(t *testing.T) {
	k := open(t)
	heard := make(chan string, 1)
	at := k.add("a", nil, server(t, func(c *net.TCPConn) {
		io.WriteString(c, "bye")
		c.CloseWrite()
		if b, _ := io.ReadAll(c); len(b) > 0 { // 空的是在檢查目標連不連得到
			heard <- string(b)
		}
	}))
	c := dial(t, at)
	b, err := io.ReadAll(c)
	if err != nil || string(b) != "bye" {
		t.Fatalf("得到 %q %v", b, err)
	}
	io.WriteString(c, "still here")
	c.CloseWrite()
	if got := <-heard; got != "still here" {
		t.Errorf("目標收到 %q", got)
	}
}

func TestBigTransferIsIntact(t *testing.T) {
	want := make([]byte, 32<<20)
	rand.Read(want)
	k := open(t)
	at := k.add("a", nil, server(t, func(c *net.TCPConn) { io.Copy(c, c); c.CloseWrite() }))
	c := dial(t, at)
	c.SetDeadline(time.Now().Add(60 * time.Second))
	go func() { c.Write(want); c.CloseWrite() }()
	got, err := io.ReadAll(c)
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("得到 %d bytes，%v", len(got), err)
	}
}

// 對方收得慢時要停下來等，不能先全部讀進記憶體。
func TestSlowReaderDoesNotFillMemory(t *testing.T) {
	k := open(t)
	const total = 256 << 20
	at := k.add("a", nil, server(t, func(c *net.TCPConn) {
		io.ReadFull(c, make([]byte, 1))
		chunk := make([]byte, 1<<20)
		for range total / len(chunk) {
			if _, err := c.Write(chunk); err != nil {
				return
			}
		}
	}))
	inUse := func() int64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m)
		return int64(m.HeapInuse)
	}
	before := inUse()
	c := dial(t, at)
	c.SetReadBuffer(64 << 10)
	c.Write([]byte("x"))
	time.Sleep(500 * time.Millisecond) // 一個 byte 都不讀
	if more := inUse() - before; more > 16<<20 {
		t.Errorf("對方沒有在讀，卻用了 %d MB", more>>20)
	}
	if got := k.detail("a").Received; got > total/2 {
		t.Errorf("對方沒有在讀，卻已經收下 %d MB", got>>20)
	}
}

func TestBalance(t *testing.T) {
	a, b, c := named(t, "a"), named(t, "b"), named(t, "c")
	names := func(k *kit, at string, times int) string {
		out := ""
		for range times {
			out += strings.TrimSuffix(ask(t, at, ""), ":")
		}
		return out
	}
	k := open(t)
	first := k.add("first", nil, a, b, c)
	if got := names(k, first, 4); got != "aaaa" {
		t.Errorf("照順序：得到 %s", got)
	}
	turns := k.add("turns", func(f *config.Forward) { f.Options.Balance = "round_robin" }, a, b, c)
	if got := names(k, turns, 6); got != "abcabc" {
		t.Errorf("輪流：得到 %s", got)
	}
	weighted := k.add("weighted", func(f *config.Forward) {
		f.Options.Balance = "round_robin"
		f.Shares = map[string]config.Share{f.Targets[0]: {Weight: 3}, f.Targets[2]: {Weight: 1, Off: true}}
	}, a, b, c)
	if got := names(k, weighted, 8); got != "aabaaaba" {
		t.Errorf("比重 3 比 1，c 停用：得到 %s", got)
	}
	k.until("停用的不用試", func() bool {
		x := k.detail("weighted").Targets
		return x[0].State == "ok" && x[1].State == "ok" && x[2].State == ""
	})
	fixed := k.add("fixed", func(f *config.Forward) { f.Options.Balance = "ip_hash" }, a, b, c)
	if got := names(k, fixed, 4); strings.Trim(got, got[:1]) != "" {
		t.Errorf("同一個來源要固定同一個：得到 %s", got)
	}
	random := k.add("random", func(f *config.Forward) { f.Options.Balance = "random" }, a, b, c)
	if got := names(k, random, 40); !strings.Contains(got, "a") || !strings.Contains(got, "b") || !strings.Contains(got, "c") {
		t.Errorf("隨機：得到 %s", got)
	}

	least := k.add("least", func(f *config.Forward) { f.Options.Balance = "least_conn" }, a, b, c)
	var held []*net.TCPConn
	for i := range 6 { // 一直連著，每個目標要分到一樣多
		held = append(held, dial(t, least))
		k.until("接上目標", func() bool {
			n := 0
			for _, x := range k.detail("least").Targets {
				n += x.Conns
			}
			return n == i+1
		})
	}
	for _, x := range k.detail("least").Targets {
		if x.Conns != 2 {
			t.Errorf("連線最少的：%+v", k.detail("least").Targets)
		}
	}
	for _, c := range held {
		c.Close()
	}
}

func TestDeadTargetIsSkipped(t *testing.T) {
	dead, alive := closedPort(t), named(t, "alive")
	k := open(t)
	at := k.add("a", func(f *config.Forward) { f.Options.RetryAfter = "300ms" }, dead, alive)
	for range 3 {
		if got := ask(t, at, "x"); got != "alive:x" {
			t.Fatalf("得到 %q", got)
		}
	}
	targets := k.detail("a").Targets
	if targets[0].State != "refused" || targets[0].Why == "" || targets[1].State != "ok" {
		t.Errorf("得到 %+v", targets)
	}
	l, err := net.Listen("tcp", dead)
	if err != nil {
		t.Skipf("那個 port 剛好被別人拿走：%v", err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			io.Copy(io.Discard, c)
			io.WriteString(c, "back")
			c.Close()
		}
	}()
	time.Sleep(350 * time.Millisecond)
	if got := ask(t, at, "x"); got != "back" {
		t.Errorf("過一下要再試前面的，得到 %q", got)
	}
}

func TestNoTargetAnswers(t *testing.T) {
	k := open(t)
	at := k.add("a", nil, closedPort(t))
	c := dial(t, at)
	if n, err := c.Read(make([]byte, 1)); n != 0 || err == nil {
		t.Errorf("連不到目標要斷線：%d %v", n, err)
	}
	k.until("記下原因", func() bool {
		r := k.detail("a").Recent
		return len(r) == 1 && r[0].Bad && strings.Contains(r[0].End, "沒有回應")
	})
	if at := k.detail("a").Recent[0]; at.To != "" {
		t.Errorf("沒有接到任何一個：%+v", at)
	}

	missing := k.add("b", nil, "devdomain-no-such-host.invalid:5432")
	dial(t, missing).Read(make([]byte, 1))
	k.until("說明找不到主機", func() bool {
		d := k.detail("b")
		return d.Targets[0].State == "unresolved" && len(d.Recent) == 1 && strings.Contains(d.Recent[0].End, "找不到主機 devdomain-no-such-host.invalid")
	})
}

func TestLimits(t *testing.T) {
	k := open(t)
	db := named(t, "db")
	at := k.add("a", func(f *config.Forward) { f.Options.MaxConns = 1 }, db)
	first := dial(t, at)
	k.until("第一條接上", func() bool { return k.detail("a").Conns == 1 })
	if _, err := dial(t, at).Read(make([]byte, 1)); err == nil {
		t.Error("第二條要被擋掉")
	}
	k.until("記下原因", func() bool {
		return slices.ContainsFunc(k.detail("a").Recent, func(c Conn) bool { return c.Bad && strings.Contains(c.End, "上限") })
	})
	first.CloseWrite()
	io.ReadAll(first)
	k.until("空出來", func() bool { return k.detail("a").Conns == 0 })
	if got := ask(t, at, "x"); got != "db:x" {
		t.Errorf("得到 %q", got)
	}

	far := k.add("b", func(f *config.Forward) { f.Options.Allow = []string{"10.0.0.0/8"} }, db)
	if _, err := dial(t, far).Read(make([]byte, 1)); err == nil {
		t.Error("不在清單上的來源要擋掉")
	}
	near := k.add("c", func(f *config.Forward) { f.Options.Allow = []string{"127.0.0.0/8"} }, db)
	if got := ask(t, near, "x"); got != "db:x" {
		t.Errorf("得到 %q", got)
	}
}

func TestIdleConnectionEnds(t *testing.T) {
	k := open(t)
	at := k.add("a", func(f *config.Forward) { f.Options.IdleTimeout = "300ms" }, server(t, func(c *net.TCPConn) { io.Copy(c, c) }))
	c := dial(t, at)
	buf := make([]byte, 1)
	for range 5 { // 一直有動靜就不能斷
		time.Sleep(150 * time.Millisecond)
		c.Write([]byte("x"))
		if _, err := io.ReadFull(c, buf); err != nil {
			t.Fatalf("還在用就被斷線：%v", err)
		}
	}
	start := time.Now()
	if _, err := c.Read(buf); err != io.EOF {
		t.Errorf("閒置太久要正常結束，得到 %v", err)
	}
	if took := time.Since(start); took < 200*time.Millisecond || took > 2*time.Second {
		t.Errorf("等了 %s", took)
	}
	k.until("記下原因", func() bool { r := k.detail("a").Recent; return len(r) == 1 && strings.Contains(r[0].End, "閒置") })
}

// 每段資料都晚一樣久，但是照樣連續送。一段一段停的話，大檔案會慢好幾十倍。
func TestDelay(t *testing.T) {
	const size = 8 << 20
	k := open(t)
	at := k.add("a", func(f *config.Forward) { f.Options.Delay = "200ms" }, server(t, func(c *net.TCPConn) {
		io.ReadFull(c, make([]byte, 1))
		c.Write(make([]byte, size))
	}))
	c := dial(t, at)
	start := time.Now()
	c.Write([]byte("x"))
	if _, err := io.ReadFull(c, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took < 200*time.Millisecond || took > 600*time.Millisecond {
		t.Errorf("第一個 byte 等了 %s", took)
	}
	n, err := io.Copy(io.Discard, c)
	if took := time.Since(start); err != nil || n != size-1 || took > 1500*time.Millisecond {
		t.Errorf("收到 %d bytes，花了 %s，%v", n, took, err)
	}
}

// 暫停時，正在傳的資料要送完，不能傳到一半斷掉。
func TestPauseFinishesWhatIsInFlight(t *testing.T) {
	const size = 4 << 20
	k := open(t)
	started := make(chan struct{})
	at := k.add("a", nil, server(t, func(c *net.TCPConn) {
		if _, err := io.ReadFull(c, make([]byte, 1)); err != nil {
			return
		}
		chunk := make([]byte, 64<<10)
		for i := range size / len(chunk) {
			c.Write(chunk)
			if i == 4 {
				close(started)
			}
			time.Sleep(2 * time.Millisecond)
		}
		c.CloseWrite()
		io.Copy(io.Discard, c)
	}))
	c := dial(t, at)
	c.Write([]byte("x"))
	idle := dial(t, at) // 沒有在傳的，不用陪著等
	got := make(chan int64, 1)
	go func() { n, _ := io.Copy(io.Discard, c); got <- n }()
	<-started
	k.until("兩條都接上", func() bool { return k.detail("a").Conns == 2 })
	k.edit("a", func(f *config.Forward) { f.Paused = true })
	if n := <-got; n != size {
		t.Errorf("只收到 %d，要的是 %d", n, size)
	}
	if _, err := io.ReadAll(idle); err != nil {
		t.Errorf("要正常結束，不是連線錯誤：%v", err)
	}
	k.until("全部結束", func() bool { return k.detail("a").Conns == 0 })
	if d := k.detail("a"); d.State != Paused || !strings.Contains(d.Recent[0].End, "暫停") {
		t.Errorf("得到 %+v", d)
	}
	if _, err := net.DialTimeout("tcp", at, time.Second); err == nil {
		t.Error("暫停之後不能還連得到")
	}
}

// 改名稱、換目標時，已經接上的連線要照舊。
func TestEditKeepsConnections(t *testing.T) {
	k := open(t)
	at := k.add("a", nil, server(t, func(c *net.TCPConn) { io.Copy(c, c) }))
	c := dial(t, at)
	echo := func() error {
		c.Write([]byte("ping"))
		_, err := io.ReadFull(c, make([]byte, 4))
		return err
	}
	if err := echo(); err != nil {
		t.Fatal(err)
	}
	other := named(t, "new")
	k.edit("a", func(f *config.Forward) { f.Name, f.Targets = "改名稱", []string{other} })
	if err := echo(); err != nil {
		t.Errorf("舊的連線斷了：%v", err)
	}
	if got := ask(t, at, "x"); got != "new:x" {
		t.Errorf("新的連線要到新的目標，得到 %q", got)
	}
	port := freeport.Pick(t)
	k.edit("a", func(f *config.Forward) { f.Port = port })
	if err := echo(); err != nil {
		t.Errorf("換 port 之後舊的連線斷了：%v", err)
	}
	if got := ask(t, net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), "x"); got != "new:x" {
		t.Errorf("得到 %q", got)
	}
	k.plan.Forwards = nil
	k.apply()
	if _, err := io.ReadAll(c); err != nil {
		t.Errorf("刪除之後要正常結束：%v", err)
	}
	if _, ok := k.e.Forward("a"); ok {
		t.Error("刪掉之後不能還查得到")
	}
}

// port 被佔住時說是誰，對方放掉之後自己接上。
func TestBusyPortIsTakenLater(t *testing.T) {
	port := freeport.Pick(t)
	taken, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	k := open(t, func(o *Options) {
		o.Who = func(protocol string, n int) *lang.Text {
			if c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(n), time.Second); err == nil {
				c.Close()
				return lang.Raw("postgres")
			}
			return nil
		}
	})
	k.add("a", func(f *config.Forward) { f.Port = port }, named(t, "db"))
	if d := k.detail("a"); d.State != Busy || !strings.Contains(d.Why, "postgres") || !strings.Contains(d.Why, strconv.Itoa(port)) {
		t.Errorf("得到 %+v", d.Status)
	}
	taken.Close()
	k.until("自己接上", func() bool { return k.detail("a").State == Listening })
	if got := ask(t, "127.0.0.1:"+strconv.Itoa(port), "x"); got != "db:x" {
		t.Errorf("得到 %q", got)
	}
}

func TestBothAddressFamilies(t *testing.T) {
	if l, err := net.Listen("tcp", "[::1]:0"); err != nil {
		t.Skipf("這個環境沒有 IPv6：%v", err)
	} else {
		l.Close()
	}
	six := func() string {
		l, err := net.Listen("tcp", "[::1]:0")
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
				io.WriteString(c, "six")
				c.Close()
			}
		}()
		_, port, _ := net.SplitHostPort(l.Addr().String())
		return "localhost:" + port
	}()
	k := open(t)
	at := k.add("a", nil, six) // 有些工具只開在 ::1
	_, port, _ := net.SplitHostPort(at)
	for _, host := range []string{"127.0.0.1", "::1"} {
		if got := ask(t, net.JoinHostPort(host, port), ""); got != "six" {
			t.Errorf("從 %s 連，得到 %q", host, got)
		}
	}
}

// 單獨重開時，照最後收到的設定恢復。
func TestRestoresAfterRestart(t *testing.T) {
	dir, db := t.TempDir(), named(t, "db")
	saved := func(o *Options) { o.Dir, o.Save = dir, true }
	k := open(t, saved)
	at := k.add("a", nil, db)
	revision := k.e.State().Revision
	k.e.Close()
	if _, err := net.DialTimeout("tcp", at, time.Second); err == nil {
		t.Fatal("關掉之後不能還連得到")
	}
	again := open(t, saved)
	if got := ask(t, at, "x"); got != "db:x" {
		t.Errorf("得到 %q", got)
	}
	if got := again.e.State().Revision; got != revision || got != k.plan.Revision() {
		t.Errorf("要認得出是同一份設定：%q %q", got, revision)
	}
}

// 定時檢查的剛好在關閉的時候開 port，關掉之後就會留著。
func TestNothingOpensWhileClosing(t *testing.T) {
	db := named(t, "db")
	for range 30 {
		k := open(t, func(o *Options) { o.Retry = time.Millisecond })
		at := k.add("a", nil, db)
		k.e.Close()
		if c, err := net.DialTimeout("tcp", at, time.Second); err == nil {
			c.Close()
			t.Fatal("關掉之後還連得到")
		}
	}
}

func TestCloseIsGraceful(t *testing.T) {
	k := open(t)
	at := k.add("a", nil, server(t, func(c *net.TCPConn) { io.Copy(c, c) }))
	c := dial(t, at)
	c.Write([]byte("hi"))
	io.ReadFull(c, make([]byte, 2))
	start := time.Now()
	k.e.Close()
	if took := time.Since(start); took > 1500*time.Millisecond {
		t.Errorf("沒有在傳東西，不用等 %s", took)
	}
	if b, err := io.ReadAll(c); err != nil || len(b) > 0 {
		t.Errorf("要正常結束：%q %v", b, err)
	}
	if err := k.e.Apply(k.plan); err == nil {
		t.Error("關掉之後不能再開")
	}
}

func TestStateIsTranslated(t *testing.T) {
	k := open(t)
	k.add("a", nil, closedPort(t))
	k.until("檢查過目標", func() bool { return k.detail("a").Targets[0].Why != "" })
	said := k.detail("a").Said("en").(Detail)
	if strings.ContainsFunc(said.Targets[0].Why, func(r rune) bool { return r > 0x3000 }) {
		t.Errorf("要換成英文：%q", said.Targets[0].Why)
	}
	if !strings.Contains(k.detail("a").Targets[0].Why, "沒有回應") {
		t.Error("不能改到原本的")
	}
}
