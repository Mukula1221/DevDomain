package edge

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/host/scan"
	"devdomain/lang"
)

// 測試執行檔重新啟動自己，當成 ssh。
func TestMain(m *testing.M) {
	if how := os.Getenv("FAKE_SSH"); how != "" {
		fakeSSH(how, os.Args[1:])
		return
	}
	os.Exit(m.Run())
}

// fakeSSH 照 -L 轉送，標準輸入關掉就結束。how 是要怎麼失敗的檔案，有內容就印出來然後結束。
func fakeSSH(how string, args []string) {
	record, _ := os.OpenFile(how+".log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	fmt.Fprintln(record, strings.Join(args, " "))
	record.Close()
	if b, err := os.ReadFile(how); err == nil {
		os.Stderr.Write(b)
		os.Exit(255)
	}
	for i, a := range args {
		if a != "-L" {
			continue
		}
		from, to := args[i+1], ""
		parts := strings.SplitN(from, ":", 3) // 127.0.0.1:port:目標
		from, to = parts[0]+":"+parts[1], parts[2]
		l, err := net.Listen("tcp", from)
		if err != nil {
			fmt.Fprintln(os.Stderr, "bind: Address already in use")
			os.Exit(255)
		}
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				go func() {
					defer c.Close()
					t, err := net.Dial("tcp", to)
					if err != nil {
						return // 真的 ssh 也是接起來之後馬上關掉
					}
					defer t.Close()
					go func() { io.Copy(t, c); t.(*net.TCPConn).CloseWrite() }()
					io.Copy(c, t)
				}()
			}
		}()
	}
	io.Copy(io.Discard, os.Stdin)
}

type fake struct {
	t    *testing.T
	file string
}

// say 讓 ssh 印出這段話就結束。空白是恢復正常。
func (f fake) say(text string) {
	if text == "" {
		os.Remove(f.file)
	} else if err := os.WriteFile(f.file, []byte(text), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f fake) calls() []string {
	b, _ := os.ReadFile(f.file + ".log")
	return strings.FieldsFunc(string(b), func(r rune) bool { return r == '\n' })
}

// openSSH 是可以透過假的 ssh 的 Edge。
func openSSH(t *testing.T) (*kit, fake) {
	f := fake{t, filepath.Join(t.TempDir(), "say")}
	k := open(t, func(o *Options) {
		o.SSH = func(args []string) *exec.Cmd {
			cmd := exec.Command(os.Args[0], args...)
			cmd.Env = append(os.Environ(), "FAKE_SSH="+f.file)
			return cmd
		}
		o.Who = func(_ string, port int) *lang.Text {
			all, err := scan.Sockets()
			if err == nil && slices.ContainsFunc(all, func(s scan.Socket) bool { return int(s.Addr.Port()) == port }) {
				return lang.Raw("ssh")
			}
			return nil
		}
		o.sshWait = 50 * time.Millisecond
	})
	return k, f
}

func bastion(f *config.Forward) { f.Options.SSH = "me@bastion:2222" }

func TestTunnel(t *testing.T) {
	k, ssh := openSSH(t)
	a, b := named(t, "a"), named(t, "b")
	at := k.add("x", func(f *config.Forward) { bastion(f); f.Options.Balance = "round_robin" }, a, b)
	if got := ask(t, at, "1") + ask(t, at, "2"); got != "a:1b:2" && got != "b:1a:2" { // 剛好在檢查目標的話，先後會不一樣
		t.Errorf("得到 %q", got)
	}
	d := k.detail("x")
	if d.SSH == nil || d.SSH.State != Connected || d.Targets[0].Address != a {
		t.Errorf("得到 %+v", d)
	}
	call := ssh.calls()[0]
	for _, want := range []string{"-N ", "BatchMode=yes", "ExitOnForwardFailure=yes", "ServerAliveInterval=", "-p 2222", "-- me@bastion"} {
		if !strings.Contains(call, want) {
			t.Errorf("ssh 的參數少了 %q：%s", want, call)
		}
	}
	if !strings.HasSuffix(call, "-- me@bastion") {
		t.Errorf("主機要在 -- 後面，不能變成選項：%s", call)
	}

	k.edit("x", func(f *config.Forward) { f.Name = "改名稱" })
	if n := len(ssh.calls()); n != 1 {
		t.Errorf("改名稱不用重連，連了 %d 次", n)
	}
	k.edit("x", func(f *config.Forward) { f.Paused = true })
	k.until("暫停之後 ssh 也要結束", func() bool { return k.detail("x").SSH == nil })
}

// 換主機時，還在用舊的那條的連線不能斷。
func TestTunnelIsKeptWhileInUse(t *testing.T) {
	k, _ := openSSH(t)
	echo := server(t, func(c *net.TCPConn) { io.Copy(c, c) })
	at := k.add("x", bastion, echo)
	c := dial(t, at)
	ping := func() error {
		c.Write([]byte("ping"))
		_, err := io.ReadFull(c, make([]byte, 4))
		return err
	}
	if err := ping(); err != nil {
		t.Fatal(err)
	}
	k.edit("x", func(f *config.Forward) { f.Options.SSH = "me@other" })
	k.until("接上新的", func() bool { s := k.detail("x").SSH; return s != nil && s.State == Connected })
	if err := ping(); err != nil {
		t.Errorf("舊的連線斷了：%v", err)
	}
	if got := ask(t, at, "x"); got != "x" {
		t.Errorf("得到 %q", got)
	}
}

func TestTunnelReconnects(t *testing.T) {
	k, ssh := openSSH(t)
	ssh.say("ssh: connect to host bastion port 2222: Connection refused\r\n")
	at := k.add("x", bastion, named(t, "db"))
	k.until("說明原因", func() bool {
		s := k.detail("x").SSH
		return s != nil && s.State == Retrying && strings.Contains(s.Why, "Connection refused")
	})
	if d := k.detail("x"); d.State != Listening || d.Targets[0].State != "" {
		t.Errorf("port 照樣開著，目標還不知道連不連得到：%+v", d.Status)
	}
	go func() { time.Sleep(200 * time.Millisecond); ssh.say("") }()
	if got := ask(t, at, "x"); got != "db:x" { // 還沒連上時先等一下，不是馬上斷線
		t.Errorf("得到 %q", got)
	}
}

// 金鑰不對時一直試，主機可能會把這台電腦封鎖。
func TestTunnelStopsWhenUserIsNeeded(t *testing.T) {
	for said, want := range map[string]string{
		"me@bastion: Permission denied (publickey).\r\n": "金鑰",
		"No ED25519 host key is known for [bastion]:2222 and you have requested strict checking.\r\nHost key verification failed.\r\n":                                                                              "尚未信任",
		"@@@@@@@@@@@@@@@@@@@@\r\n@    WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!     @\r\n@@@@@@@@@@@@@@@@@@@@\r\nIT IS POSSIBLE THAT SOMEONE IS DOING SOMETHING NASTY!\r\nHost key verification failed.\r\n": "與上次不同",
		"command-line: line 0: Bad configuration option: foo\r\n": "Bad configuration option",
	} {
		k, ssh := openSSH(t)
		ssh.say(said)
		k.add("x", bastion, named(t, "db"))
		k.until("停下來："+want, func() bool {
			s := k.detail("x").SSH
			return s != nil && s.State == Stopped && strings.Contains(s.Why, want)
		})
		tried := len(ssh.calls())
		time.Sleep(300 * time.Millisecond)
		if n := len(ssh.calls()); n != tried {
			t.Errorf("%s：不能一直試，又試了 %d 次", want, n-tried)
		}
		ssh.say("")
		k.e.Check("x") // 使用者按「再試一次」
		k.until("接上", func() bool { return k.detail("x").SSH.State == Connected })
	}
}

func TestTunnelSaysTargetIsClosed(t *testing.T) {
	k, _ := openSSH(t)
	k.add("x", bastion, closedPort(t))
	k.until("說是從那台主機連不到", func() bool {
		x := k.detail("x").Targets[0]
		return x.State == failed && strings.Contains(x.Why, "bastion")
	})
}

func TestTunnelNeedsSSH(t *testing.T) {
	k := open(t)
	k.add("x", bastion, named(t, "db"))
	if d := k.detail("x"); d.State != Broken || !strings.Contains(d.Why, "SSH") {
		t.Errorf("得到 %+v", d.Status)
	}
	missing := open(t, func(o *Options) {
		o.SSH = func([]string) *exec.Cmd { return exec.Command("devdomain-no-such-program") }
	})
	missing.add("x", bastion, named(t, "db"))
	missing.until("說沒有 ssh", func() bool {
		s := missing.detail("x").SSH
		return s != nil && s.State == Stopped && strings.Contains(s.Why, "ssh")
	})
}

// 剛接上時會試連一次目標。這時候關閉的話，不能因為那條連線還沒放掉就一直等。
func TestCloseRightAfterConnecting(t *testing.T) {
	for i := range 40 {
		k, _ := openSSH(t)
		k.add("x", bastion, named(t, "db"))
		k.until("接上", func() bool { s := k.detail("x").SSH; return s != nil && s.State == Connected })
		time.Sleep(time.Duration(i) * 100 * time.Microsecond) // 每次剛好碰到不一樣的時候
		closed := make(chan struct{})
		go func() { k.e.Close(); close(closed) }()
		select {
		case <-closed:
		case <-time.After(5 * time.Second):
			t.Fatalf("第 %d 次關不掉", i+1)
		}
	}
}

func TestCloseStopsTunnels(t *testing.T) {
	k, _ := openSSH(t)
	at := k.add("x", bastion, named(t, "db"))
	ask(t, at, "x")
	start := time.Now()
	k.e.Close()
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("等了 %s", took)
	}
	all, err := scan.Sockets()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range all {
		if p, err := scan.Inspect(s.PID); err == nil && p.Parent == os.Getpid() {
			t.Errorf("ssh 還在跑：%+v", p)
		}
	}
}
