// Package edge 轉送這台電腦的 port，也收下開發中的程式寄出的信。
// 電腦上的 devdomain-host 和 container 裡的管理程式用同一份，差別只有開在哪些位址、怎麼連回這台電腦。
package edge

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/edge/mailbox"
	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

// Options 是兩邊不一樣的地方。
type Options struct {
	Dir  string // 放設定和信的資料夾
	Save bool   // 記住最後收到的設定，重開時照著恢復

	Listen []string // port 要開在哪些位址，空的是全部
	// Hosts 是目標寫 localhost 時，依序要連哪些位址。沒有給就是這台電腦自己
	Hosts func() []string
	// Who 是誰開著某個 port，沒有人就是 nil。沒有給就只看開不開得起來。呼叫時不會佔著鎖，可以回頭問 Holds
	Who   func(protocol string, port int) *lang.Text
	Retry time.Duration // port 被佔住時，多久再試一次。沒填是 2 秒
	// SSH 準備好執行 ssh 的指令，標準輸入關掉時要結束。有給的話 Who 也要給。沒有給就不能透過 SSH
	SSH func(args []string) *exec.Cmd
	// Arrived 在收到新的信、而且設定要通知時呼叫。同時收到好幾封時只呼叫一次。沒有給就不通知
	Arrived func([]mailbox.Letter)

	// 下面兩個只有測試會改
	sshWait time.Duration // SSH 斷線之後等多久再試
	gather  time.Duration // 收到信之後等多久才通知
}

// Plan 是要照著做的設定，由管理程式送過來。
type Plan struct {
	Forwards []config.Forward `json:"forwards"`
	Recent   int              `json:"recent"` // 每筆轉送留幾條最近的連線
	Mail     Mail             `json:"mail"`
	Grace    string           `json:"grace"`  // 中斷連線時最多等多久
	Certs    map[string]Cert  `json:"certs"`  // 收 TLS 用的，用網域找。沒有填網域的是空白
	Linked   []Linked         `json:"linked"` // 每次都要送，沒有就是空的。nil 是舊版送的，不知道有沒有
}

// Linked 是有網域指到的伺服器。
type Linked struct {
	Project string `json:"project"`
	Server  string `json:"server"`
}

// Revision 用來比對兩邊是不是同一份。
func (p Plan) Revision() string {
	b, err := json.Marshal(p)
	if err != nil {
		panic(err) // 結構裡只有基本型別，不會發生
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

const defaultGrace = 2 * time.Second

func (p Plan) grace() time.Duration {
	if d, err := config.ParseDuration(p.Grace); err == nil && d > 0 {
		return min(d, time.Minute) // 關掉 DevDomain 時要等它，不能太久
	}
	return defaultGrace
}

var errClosed = lang.T("DevDomain 正在關閉")

// Edge 照著 Plan 開 port。
type Edge struct {
	o     Options
	ctx   context.Context
	stop  context.CancelFunc
	tends sync.WaitGroup // 定時檢查的
	conns sync.WaitGroup // 還沒結束的連線，用 enter 加

	tunnels sync.WaitGroup  // 還沒停掉的 ssh
	over    context.Context // 連線都結束之後才結束，ssh 要留到那時候
	finish  context.CancelFunc

	post     *post
	applying sync.Mutex // 一次只換一份設定

	mu       sync.Mutex
	plan     Plan
	revision string
	forwards map[string]*forward
	closed   bool
}

// New 準備好之後，會先照上次收到的設定恢復。
func New(o Options) (*Edge, error) {
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return nil, err
	}
	o.Retry, o.gather = cmp.Or(o.Retry, 2*time.Second), cmp.Or(o.gather, gatherFor)
	if o.Hosts == nil {
		o.Hosts = func() []string { return []string{"127.0.0.1", "::1"} } // 有些工具只開在 ::1
	}
	e := &Edge{o: o, forwards: map[string]*forward{}}
	e.ctx, e.stop = context.WithCancel(context.Background())
	e.over, e.finish = context.WithCancel(context.Background())
	e.post = newPost(e)
	if o.Save {
		if err := e.restore(); err != nil {
			return nil, err
		}
	}
	e.tends.Go(e.tend)
	return e, nil
}

func (e *Edge) file() string { return filepath.Join(e.o.Dir, "edge.json") }

func (e *Edge) restore() error {
	b, err := os.ReadFile(e.file())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var p Plan
	if json.Unmarshal(b, &p) != nil {
		return nil // 檔案壞了。管理程式會發現不是同一份，再送一次
	}
	e.follow(p)
	return nil
}

// Apply 換成新的設定。個別的 port 開不起來不算錯，原因在 State 裡。
func (e *Edge) Apply(p Plan) error {
	e.applying.Lock()
	defer e.applying.Unlock()
	e.mu.Lock()
	closed, same := e.closed, e.revision == p.Revision()
	e.mu.Unlock()
	if closed {
		return errClosed
	}
	if same {
		return nil
	}
	if e.o.Save {
		b, err := json.Marshal(p)
		if err == nil {
			err = filesys.WriteFile(e.file(), b, 0o600) // 裡面有憑證的私鑰
		}
		if err != nil {
			return lang.T("無法儲存轉送設定：{why}", err)
		}
	}
	e.follow(p)
	return nil
}

// follow 照著 p 開關。要先拿到 applying 的鎖。
func (e *Edge) follow(p Plan) {
	e.arrange(p)
	// 該關的都關了才開，兩筆互換 port 時才不會搶到
	for _, f := range e.all() {
		f.listen()
	}
	e.post.listen()
}

func (e *Edge) arrange(p Plan) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for id, f := range e.forwards {
		if !slices.ContainsFunc(p.Forwards, func(x config.Forward) bool { return x.ID == id }) {
			f.end(lang.T("轉送已刪除"))
			delete(e.forwards, id)
		}
	}
	for _, x := range p.Forwards {
		f := e.forwards[x.ID]
		if f == nil {
			f = newForward(e)
			e.forwards[x.ID] = f
		}
		f.change(newSetup(x, p))
	}
	e.post.change(p.Mail, p.Certs)
	e.plan, e.revision = p, p.Revision()
}

func (e *Edge) all() []*forward {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Collect(maps.Values(e.forwards))
}

// tend 定時再試開不起來的 port，和連不到的目標。
func (e *Edge) tend() {
	tick := time.NewTicker(e.o.Retry)
	defer tick.Stop()
	for {
		select {
		case <-e.ctx.Done():
			return
		case <-tick.C:
		}
		for _, f := range e.all() {
			f.listen()
			f.recheck()
		}
		e.post.listen()
	}
}

// listens 是 port 要開在哪些位址。沒有 IPv6 的電腦就不開 ::1。
func (e *Edge) listens() []string {
	if len(e.o.Listen) == 0 {
		return []string{""}
	}
	return slices.DeleteFunc(slices.Clone(e.o.Listen), func(host string) bool { return host == "::1" && !hasV6() })
}

var hasV6 = sync.OnceValue(func() bool {
	l, err := net.Listen("tcp", "[::1]:0")
	if err == nil {
		l.Close()
	}
	return err == nil
})

// Linked 是有網域指到的伺服器。還沒有收到過是 nil，這時不能當成沒有。
func (e *Edge) Linked() []Linked {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.plan.Linked
}

// State 是現在的狀況，給畫面和指令看。
type State struct {
	Revision string            `json:"revision"` // 照著哪一份設定在跑
	Forwards map[string]Status `json:"forwards"` // 用編號找
	Mail     MailState         `json:"mail"`
}

// Said 是換成某一種語言的。
func (s State) Said(c lang.Code) any {
	all := make(map[string]Status, len(s.Forwards))
	for id, x := range s.Forwards {
		all[id] = x.said(c)
	}
	s.Forwards, s.Mail = all, s.Mail.said(c)
	return s
}

func (e *Edge) State() State {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := State{Revision: e.revision, Forwards: map[string]Status{}, Mail: e.post.state()}
	for id, f := range e.forwards {
		s.Forwards[id] = f.status()
	}
	return s
}

// Forward 是一筆轉送的細節：目標、最近的連線。
func (e *Edge) Forward(id string) (Detail, bool) {
	e.mu.Lock()
	f := e.forwards[id]
	e.mu.Unlock()
	if f == nil {
		return Detail{}, false
	}
	return f.detail(), true
}

// Holds 是這裡的哪一個正拿著這台電腦的某個 TCP port，沒有是 nil。
func (e *Edge) Holds(port int) *lang.Text {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, f := range e.forwards {
		if f.place() == (place{config.TCP, port}) {
			return lang.T("port 轉送「{name}」", f.now.Load().Title())
		}
	}
	if e.post.place() == (place{config.TCP, port}) {
		return lang.T("DevDomain 的「信件」")
	}
	return nil
}

// Uses 是不是有哪一個要用這個 port，沒有開起來的也算。
func (e *Edge) Uses(port int) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return (e.plan.Mail.On && e.plan.Mail.Port == port) || slices.ContainsFunc(e.plan.Forwards, func(f config.Forward) bool { return f.Port == port })
}

// checkAgain 是剛試過的目標，隔多久才再試一次。
const checkAgain = 5 * time.Second

// Check 馬上再試一次：port 開不起來的再開，目標再連一次看看。
func (e *Edge) Check(id string) {
	e.mu.Lock()
	f := e.forwards[id]
	e.mu.Unlock()
	if f == nil {
		return
	}
	f.listen()
	if t := f.via(); t != nil {
		t.retry()
	}
	go f.check(checkAgain)
}

// Close 放掉全部的 port，等連線好好結束。
func (e *Edge) Close() {
	e.applying.Lock()
	defer e.applying.Unlock()
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.closed = true
	for _, f := range e.forwards {
		f.end(errClosed)
	}
	e.post.end()
	e.mu.Unlock()
	e.stop()
	e.tends.Wait()
	e.conns.Wait()
	e.finish()
	e.tunnels.Wait()
}

// enter 記下多了一條連線，結束時要呼叫 e.conns.Done。正在關閉時不能再加，回傳 false。
func (e *Edge) enter() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return false
	}
	e.conns.Add(1)
	return true
}
