package edge

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"net"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"devdomain/internal/config"
	"devdomain/lang"
)

// 透過 SSH 的連線現在怎樣。
const (
	Connecting = "connecting"
	Connected  = "connected"
	Retrying   = "retrying" // 斷了，等一下會再試
	Stopped    = "stopped"  // 要使用者處理，不會自己再試
)

// Tunnel 是 SSH 連線的現況。
type Tunnel struct {
	State string `json:"state"`
	Why   string `json:"why"`

	why *lang.Text
}

const (
	firstSSHWait = time.Second // 斷線之後等多久再試，每次加倍
	mostSSHWait  = time.Minute
	loginLimit   = 30 * time.Second // 連上主機之後，登入最多等多久
	stopLimit    = 2 * time.Second
)

// tunnel 執行一個 ssh，把這台電腦的臨時 port 接到那台主機看得到的目標。
type tunnel struct {
	edge    *Edge
	via     string // 使用者@主機:port
	targets []string
	limit   time.Duration
	up      func() // 接上時呼叫

	ctx  context.Context
	stop context.CancelFunc
	kick chan struct{} // 不要等了，馬上再試

	mu      sync.Mutex
	state   Tunnel
	ports   map[string]int // 目標 → 臨時的 port。沒有接上是空的
	changed chan struct{}  // 狀態變了就關掉，換一個新的
	users   int            // 還有幾條連線在用
	retired bool           // 沒有人用就可以停了
}

func (e *Edge) openTunnel(s *setup, up func()) *tunnel {
	t := &tunnel{edge: e, via: s.Options.SSH, targets: s.Targets, limit: s.dial, up: up, kick: make(chan struct{}, 1), changed: make(chan struct{}), state: Tunnel{State: Connecting}}
	t.ctx, t.stop = context.WithCancel(e.over)
	e.tunnels.Go(t.run)
	return t
}

func (t *tunnel) same(s *setup) bool {
	return t != nil && t.via == s.Options.SSH && t.limit == s.dial && slices.Equal(t.targets, s.Targets)
}

func (t *tunnel) status() *Tunnel {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := t.state
	out.Why = out.why.String()
	return &out
}

func (t *tunnel) set(state string, why *lang.Text, ports map[string]int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.state, t.ports = Tunnel{State: state, why: why}, ports
	close(t.changed)
	t.changed = make(chan struct{})
}

// retire 還有連線在用的話，等它們結束才停。
func (t *tunnel) retire() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.retired = true
	if t.users == 0 {
		t.stop()
	}
}

func (t *tunnel) leave() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.users--; t.users == 0 && t.retired {
		t.stop()
	}
}

// errTunnel 是 SSH 還沒接上，不是目標的問題。
type errTunnel struct{ *lang.Text }

// dial 從臨時的 port 連到目標。還沒接上就等到 ctx 結束。
func (t *tunnel) dial(ctx context.Context, address string) (half, error) {
	for {
		t.mu.Lock()
		port, state, changed := t.ports[address], t.state, t.changed
		if port != 0 {
			t.users++
		}
		t.mu.Unlock()
		if port != 0 {
			var d net.Dialer
			c, err := d.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
			if err != nil {
				t.leave()
				return nil, err
			}
			return &tunneled{half: c.(*net.TCPConn), leave: sync.OnceFunc(t.leave)}, nil
		}
		if state.State == Stopped {
			return nil, errTunnel{lang.T("SSH 沒有接上：{why}", state.why)}
		}
		select {
		case <-changed:
		case <-ctx.Done():
			if state.why == nil {
				return nil, errTunnel{lang.T("SSH 還沒接上")}
			}
			return nil, errTunnel{lang.T("SSH 沒有接上：{why}", state.why)}
		}
	}
}

// tunneled 關掉時說一聲，才知道還有沒有人在用。
type tunneled struct {
	half
	leave func()
}

func (c *tunneled) Close() error {
	defer c.leave()
	return c.half.Close()
}

func (t *tunnel) run() {
	first := cmp.Or(t.edge.o.sshWait, firstSSHWait)
	wait := first
	for {
		began := time.Now()
		why, waits := t.once()
		if t.ctx.Err() != nil {
			return
		}
		if time.Since(began) > mostSSHWait { // 連著一陣子才斷的，重新開始算
			wait = first
		}
		var again <-chan time.Time
		if waits {
			t.set(Stopped, why, nil)
		} else {
			t.set(Retrying, why, nil)
			again = time.After(wait)
		}
		select {
		case <-t.ctx.Done():
			return
		case <-t.kick:
			wait = first
			t.set(Connecting, nil, nil)
		case <-again:
			wait = min(wait*2, mostSSHWait)
		}
	}
}

// retry 使用者按了再試一次。已經接上的不受影響。
func (t *tunnel) retry() {
	select {
	case <-t.kick: // 上次按的還沒用到
	default:
	}
	if t.status().State != Connected {
		t.kick <- struct{}{}
	}
}

// once 執行一次 ssh，到它結束為止。waits 是要使用者處理，不用再試。
func (t *tunnel) once() (why *lang.Text, waits bool) {
	ports, err := idlePorts(len(t.targets))
	if err != nil {
		return lang.T("找不到空的 port：{why}", err), false
	}
	byTarget := map[string]int{}
	for i, target := range t.targets {
		byTarget[target] = ports[i]
	}
	args, err := t.arguments(byTarget)
	if err != nil {
		return lang.Wrap(err), true
	}
	cmd := t.edge.o.SSH(args)
	said := &tail{}
	cmd.Stderr = said
	stdin, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	if errors.Is(err, exec.ErrNotFound) {
		return lang.T("這台電腦沒有 ssh 指令"), true
	}
	if err != nil {
		return lang.T("ssh 開不起來：{why}", err), true
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	defer func() {
		stdin.Close()
		select {
		case <-exited:
		case <-time.After(stopLimit):
			cmd.Process.Kill()
			<-exited
		}
	}()

	limit := time.After(t.limit + loginLimit)
	check := time.NewTicker(50 * time.Millisecond)
	defer check.Stop()
	for !t.listening(ports) {
		select {
		case <-t.ctx.Done():
			return nil, false
		case <-exited:
			return reasonOf(t.via, said.String())
		case <-limit:
			return lang.T("{targets}沒有回應", t.via), false
		case <-check.C:
		}
	}
	t.set(Connected, nil, byTarget)
	go t.up()
	select {
	case <-t.ctx.Done():
		return nil, false
	case <-exited:
		return reasonOf(t.via, said.String())
	}
}

// listening 是 ssh 登入成功、port 都開好了。不能連過去看，每連一次，那台主機就會真的去連目標。
func (t *tunnel) listening(ports []int) bool {
	return !slices.ContainsFunc(ports, func(port int) bool { return t.edge.o.Who(config.TCP, port) == nil })
}

// arguments 是 ssh 的參數。主機放在 -- 後面，不會被當成選項。
func (t *tunnel) arguments(ports map[string]int) ([]string, error) {
	user, host, port, err := config.ParseSSH(t.via)
	if err != nil {
		return nil, err
	}
	args := []string{
		"-N", "-T", "-a", "-x", "-o", "BatchMode=yes", "-o", "ExitOnForwardFailure=yes", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3",
		// 使用者的設定檔可能會共用連線，那樣 ssh 會馬上結束，看不出斷了沒
		"-o", "ControlMaster=no", "-o", "ControlPath=none",
		"-o", "ConnectTimeout=" + strconv.Itoa(max(1, int(t.limit.Seconds()))), "-o", "LogLevel=ERROR",
	}
	for _, target := range t.targets {
		x, err := config.ParseEndpoint(target)
		if err != nil {
			return nil, err
		}
		args = append(args, "-L", "127.0.0.1:"+strconv.Itoa(ports[target])+":"+x.String())
	}
	if port != 0 {
		args = append(args, "-p", strconv.Itoa(port))
	}
	if user != "" {
		host = user + "@" + host
	}
	return append(args, "--", host), nil
}

// idlePorts 找幾個空的 port。放掉到 ssh 打開之間可能會被搶走，ssh 會結束，再試一次就好。
func idlePorts(n int) ([]int, error) {
	out := make([]int, n)
	for i := range out {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		defer l.Close() // 全部挑好才放掉，才不會重複
		out[i] = l.Addr().(*net.TCPAddr).Port
	}
	return out, nil
}

// needsUser 是再試幾次都一樣的錯誤。
var needsUser = regexp.MustCompile(`(?i)permission denied|host key verification failed|identification has changed|too many authentication failures|no matching (?:host key|key exchange|cipher)|bad configuration option|bad owner or permissions`)

// reasonOf 從 ssh 印出來的字找出為什麼結束。
func reasonOf(via, said string) (why *lang.Text, waits bool) {
	last := ""
	for line := range strings.Lines(said) {
		if line = strings.TrimSpace(line); strings.Trim(line, "@") != "" {
			last = line
		}
	}
	waits = needsUser.MatchString(said)
	lower := strings.ToLower(said)
	switch {
	case strings.Contains(lower, "identification has changed"):
		return lang.T("{host}的主機金鑰跟上次不一樣", via), true
	case strings.Contains(lower, "host key verification failed"):
		return lang.T("這台電腦還不認得{host}", via), true
	case strings.Contains(lower, "permission denied"):
		return lang.T("{host}不接受這台電腦的金鑰", via), true
	case last == "":
		return lang.T("SSH 斷線了"), waits
	}
	return lang.Raw(last), waits
}

// tail 只留最後一段輸出。
type tail struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf.Write(p)
	if extra := t.buf.Len() - 8<<10; extra > 0 {
		t.buf.Next(extra)
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.buf.String()
}

// refusedThere 是那台主機連不到目標。ssh 會先接起來，發現連不到再關掉，所以要等一下才看得出來。
func refusedThere(c net.Conn) bool {
	c.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
	defer c.SetReadDeadline(time.Time{})
	n, err := c.Read(make([]byte, 1))
	var slow net.Error
	return n == 0 && err != nil && (errors.Is(err, io.EOF) || !(errors.As(err, &slow) && slow.Timeout()))
}
