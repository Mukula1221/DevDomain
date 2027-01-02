package host

import (
	"cmp"
	"context"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"devdomain/internal/edge"
	"devdomain/internal/edge/mailbox"
	"devdomain/internal/host/control"
	"devdomain/internal/host/gate"
	"devdomain/internal/host/project"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/runner"
	"devdomain/internal/host/scan"
	"devdomain/internal/host/share"
	"devdomain/internal/host/tray"
	"devdomain/internal/host/upgrade"
	"devdomain/internal/host/view"
	"devdomain/internal/mask"
	"devdomain/internal/release"
	"devdomain/lang"
)

// 這些程式就算在專案資料夾裡開了 port，也不是開發 server。
var notServers = regexp.MustCompile(`(?i)^(code|cursor|windsurf|devenv|rider|idea|webstorm|pycharm|goland|servicehub|msbuild|vbcscompiler|testhost|claude|chrome|chromium|msedge|firefox|git|ssh|podman|docker|wslrelay|gvproxy)\b`)

// 認不出專案時，只列出這些程式，不然會混進一堆跟開發無關的。
var runtimes = regexp.MustCompile(`(?i)^(node|dotnet|python|python3|java|ruby|php|bun|deno)$`)

type kind int

const (
	other kind = iota // 跟開發無關
	mine              // 認得出專案
	loose             // 認不出專案
)

// entry 是一個開了 port 的程式。
type entry struct {
	kind    kind
	process scan.Process
	place   project.Place
	look    project.Look
	ports   map[int]*port
	// 用 DevDomain 給的 port 開起來的，root 是最上層的程式
	root, want int
	job        string
}

type port struct {
	addrs  []netip.Addr
	answer answer
	asking bool
	tried  bool
	next   time.Time
}

type agent struct {
	ctx      context.Context
	o        control.Options
	registry *registry.Registry
	gate     *gate.Gate
	edge     *edge.Edge
	shares   *share.Shares
	runner   *runner.Runner
	diary    *diary
	wake     chan struct{}
	ended    chan struct{}         // 有 server 結束了
	mail     chan []mailbox.Letter // 剛收到、要通知的信
	started  int64
	show     func(folder string) error // 用檔案總管打開
	choose   func() (string, error)    // 請使用者選一個資料夾
	terminal func(folder, name string, command []string) error
	choosing sync.Mutex // 一次只跳一個視窗

	upgrade  *upgrade.Upgrader
	upgraded chan view.Upgrade // 換上新版之後的結果
	newer    atomic.Pointer[string]

	visits   visits
	boxes    *boxes
	linuxes  *linuxes
	restarts sync.Mutex // 一次只重新啟動一個，不然別人會剛好看到停掉、還沒重開的空檔
	power    sync.Mutex // 決定要啟動哪些，到真的啟動之前，不能有別人也在做。要同時拿 round 的話，先拿這個
	round    sync.Mutex // 一次只檢查一輪
	syncing  sync.Mutex
	view     sync.RWMutex // 狀態和 port 要一起換好，別人才能看。不然顯示在跑了，平常的 port 卻還沒接上
	mu       sync.Mutex
	known    map[int]*entry
	launched map[int]launched   // 用最上層程式的 PID 找
	queue    map[string]*queued // 排隊中的，用 runner 的編號找

	preparing locks // 一個分支或一個套件資料夾，同時只有一個人在準備
	memory    *memory
	stock     stock
	pause     pause
	works     works
	plans     plans
	restock   chan struct{} // 改了群組裡有哪些 container，馬上再看一次
	restored  chan restored // 恢復上次執行中的，有結果了

	listening listening
	unseen    unseen
}

func newAgent(ctx context.Context, o control.Options, r *registry.Registry, g *gate.Gate) *agent {
	if real, err := filepath.EvalSymlinks(o.Only); o.Only != "" && err == nil {
		o.Only = real
	}
	a := &agent{ctx: ctx, o: o, registry: r, gate: g, diary: newDiary(o, r), boxes: newBoxes(), linuxes: newLinuxes(o), wake: make(chan struct{}, 1), ended: make(chan struct{}, 1), upgraded: make(chan view.Upgrade, 1), started: time.Now().UnixNano(), known: map[int]*entry{}, launched: map[int]launched{}, queue: map[string]*queued{}, memory: openMemory(o.Path("reopen.json")), restored: make(chan restored, 1), restock: make(chan struct{}, 1), works: works{all: map[string]*work{}}}
	a.boxes.heard = a.linuxes.heard
	a.show, a.choose = tray.Open, func() (string, error) { return tray.Choose(lang.T("選擇資料夾").In(a.own())) }
	a.terminal = tray.Terminal
	if o.Only != "" { // 整體測試時，不要在使用者的畫面上跳出視窗
		a.terminal = func(string, string, []string) error { return nil }
		a.show, a.choose = func(string) error { return nil }, func() (string, error) { return a.o.Only, nil }
	}
	a.runner = runner.New(func() {
		a.syncJobs()
		a.poke()
		signal(a.ended)
	})
	a.runner.Lang = a.own
	g.Wake, g.Console, g.Lost = a.visit, a.console, func() { signal(a.boxes.wake) }
	g.Behind = a.behind
	a.openShares()
	source, err := release.From(o.Proxy, o.Releases)
	if err != nil {
		logf("{why}", err) // 只有更新自己用不到，其他照常
	}
	a.upgrade = upgrade.New(ctx, o, source, a.ours, spawn, func(what *lang.Text) { logf("{what}", what) }, func(u view.Upgrade) { a.upgraded <- u })
	return a
}

// ours 是現在從 DevDomain 啟動的 server，更新完要再開起來。
func (a *agent) ours() (out []upgrade.Running) {
	for _, j := range a.runner.Jobs() {
		if j.Failed || j.Stopping || j.Project == "" {
			continue
		}
		i := slices.IndexFunc(out, func(r upgrade.Running) bool { return r.Project == j.Project && r.Copy == j.Copy })
		if i < 0 {
			out, i = append(out, upgrade.Running{Project: j.Project, Copy: j.Copy}), len(out)
		}
		out[i].Servers = append(out[i].Servers, j.Server)
	}
	return out
}

// own 是右下角的圖示和 log 要用的語言：使用者在管理畫面選的，沒有選就用系統的。
func (a *agent) own() lang.Code { return cmp.Or(a.o.Chosen(), a.o.System) }

// remember 記住管理程式說的：使用者選了什麼語言、DevDomain 有沒有新版。要先確認過 token。
func (a *agent) remember(r *http.Request) {
	if v, told := r.Header[http.CanonicalHeaderKey(control.NewerHeader)]; told && len(v) == 1 {
		a.newer.Store(&v[0])
	}
	if c := lang.Code(r.Header.Get(control.ChosenHeader)); c != "" {
		if err := a.o.Remember(c); err != nil {
			logf("無法儲存選擇的語言：{why}", err)
		}
	}
}

// speaks 是回答要用的語言，由對方指定。
func (a *agent) speaks(r *http.Request) lang.Code {
	if c := lang.Code(r.Header.Get(control.LangHeader)); lang.Valid(c) {
		return c
	}
	return a.own()
}

// run 定時檢查，直到 ctx 結束。
func (a *agent) run() {
	failed := ""
	for a.ctx.Err() == nil {
		message := ""
		if err := a.refresh(); err != nil {
			message = lang.Say(lang.Console(), err)
		}
		if message != failed && message != "" { // 同一個錯誤不要每秒記一次
			logf("{why}", message)
		}
		failed = message
		a.proceed()
		select {
		case <-a.ctx.Done():
		case <-a.wake:
		case <-time.After(a.registry.CheckEvery()):
		}
	}
}

// poke 讓下一輪馬上開始。
func (a *agent) poke() { signal(a.wake) }

// refresh 查一次現在有哪些 server，並更新網址和 port。
func (a *agent) refresh() error {
	a.round.Lock()
	defer a.round.Unlock()
	at := time.Now()
	sockets, err := scan.Sockets()
	if err != nil {
		return err
	}
	open := map[int]map[int][]netip.Addr{} // PID → port → 位址
	for _, s := range sockets {
		if s.PID == 0 || s.PID == os.Getpid() {
			continue
		}
		if open[s.PID] == nil {
			open[s.PID] = map[int][]netip.Addr{}
		}
		n := int(s.Addr.Port())
		open[s.PID][n] = append(open[s.PID][n], s.Addr.Addr())
	}

	a.mu.Lock()
	for pid, e := range a.known {
		if at, alive := scan.Started(pid); !alive || (at != 0 && at != e.process.Started) {
			delete(a.known, pid)
		}
	}
	for pid, l := range a.launched {
		if at, alive := scan.Started(pid); !alive || (l.started != 0 && at != l.started) {
			delete(a.launched, pid)
		}
	}
	var strangers []int
	for pid := range open {
		if a.known[pid] == nil {
			strangers = append(strangers, pid)
		}
	}
	a.mu.Unlock()
	for _, pid := range strangers { // 要讀檔案，不能佔著鎖
		e := a.meet(pid)
		a.mu.Lock()
		a.known[pid] = e
		a.mu.Unlock()
		if e.kind != other {
			go a.watch(e)
		}
	}

	a.mu.Lock()
	var found, unknown []registry.Running
	var ready []runner.Job     // 剛剛才打得開的
	right := map[string]bool{} // 有開在給的 port 上的
	for pid, e := range a.known {
		if e.kind == other {
			continue
		}
		a.track(e, open[pid])
		if x, ok := e.running(); ok && e.kind == mine {
			found = append(found, x)
			if x.Given && x.Port == e.want {
				right[e.key()] = true
			}
			if x.Job != "" {
				if j, first := a.runner.Ready(x.Job); first {
					a.diary.ready(j)
					ready = append(ready, j)
				}
			}
		} else if ok {
			x.Process.Command = shown(x.Process)
			unknown = append(unknown, x)
		}
	}
	// 同一次啟動開了好幾個程式時，用給的 port 的那一個才是 server
	found = slices.DeleteFunc(found, func(x registry.Running) bool {
		e := a.known[x.Process.PID]
		return x.Given && x.Port != e.want && right[e.key()]
	})
	a.mu.Unlock()
	order := func(x, y registry.Running) int {
		return cmp.Or(cmp.Compare(x.Process.Started, y.Process.Started), x.Process.PID-y.Process.PID)
	}
	for _, j := range ready {
		a.memory.opened(j)
	}
	slices.SortFunc(found, order)
	slices.SortFunc(unknown, order)
	a.view.Lock()
	defer a.view.Unlock()
	if err := a.registry.Set(found, unknown); err != nil {
		return err
	}
	a.apply()
	a.listening.set(sockets, at)
	a.diary.look(time.Now())
	a.rest(time.Now())
	return nil
}

// apply 照目前的決定接手或放掉 port。
func (a *agent) apply() { a.registry.SetBlocked(a.gate.Sync()) }

// meet 第一次看到一個程式時，查它是誰。
func (a *agent) meet(pid int) *entry {
	e := &entry{ports: map[int]*port{}}
	p, err := scan.Inspect(pid)
	if err != nil { // 別的使用者或系統的程式
		at, _ := scan.Started(pid)
		e.process = scan.Process{PID: pid, Started: at}
		return e
	}
	e.process = p
	if notServers.MatchString(p.Name) {
		return e
	}
	place, ok := project.LocateProcess(p, scan.Inspect)
	if l, root, given := a.origin(pid); given {
		e.root, e.want, e.job = root, l.port, l.job
		if !ok || place.Root != l.place.Root { // 認不出來，或執行的是別的地方的程式，以啟動時說的為準
			place, ok = l.place, true
		} else {
			place.Main, place.Copy = l.place.Main, l.place.Copy // 使用者可能指定了別的專案
		}
	}
	if ok {
		if a.covers(place.Root) {
			if e.root == 0 && !a.registry.Lists(place) && project.IsTest(place, p) { // 使用者自己指定的，和已經在清單上的照舊
				return e
			}
			e.kind, e.place = mine, place
			e.look = project.Inspect(filepath.Join(place.Root, filepath.FromSlash(place.Server)))
		}
		return e
	}
	if runtimes.MatchString(p.Name) && a.covers(p.Folder) && !installed(p.Command) {
		e.kind = loose
	}
	return e
}

// origin 找出一個程式是不是用 DevDomain 給的 port 開起來的，隔幾層都算。
func (a *agent) origin(pid int) (l launched, root int, ok bool) {
	a.mu.Lock()
	roots := map[int]bool{}
	for pid := range a.launched {
		roots[pid] = true
	}
	a.mu.Unlock()
	if len(roots) == 0 {
		return l, 0, false
	}
	if root, ok = scan.Under(pid, roots); ok {
		a.mu.Lock()
		l, ok = a.launched[root]
		a.mu.Unlock()
	}
	return l, root, ok
}

// key 分辨同一次啟動的同一個 server。
func (e *entry) key() string { return strconv.Itoa(e.root) + " " + e.place.Server }

func (a *agent) covers(folder string) bool {
	if a.o.Only == "" {
		return true
	}
	rel, err := filepath.Rel(a.o.Only, folder)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

var appFolders = regexp.MustCompile(`(?i)[\\/](Program Files[^\\/]*|WindowsApps)[\\/][^"]*[\\/][^"]*\.(js|mjs|cjs|dll|py)|\.app/Contents/`)

// installed 是安裝好的應用程式自己開的 port，例如有些桌面程式會自己帶一個 node。
func installed(command string) bool { return appFolders.MatchString(command) }

// shown 是顯示在畫面上的指令：不要執行檔的完整路徑，也遮掉密碼。
func shown(p scan.Process) string {
	rest := ""
	if after, quoted := strings.CutPrefix(p.Command, `"`); quoted {
		_, rest, _ = strings.Cut(after, `"`)
	} else {
		_, rest, _ = strings.Cut(p.Command, " ")
	}
	return mask.Command(strings.TrimSpace(p.Name + " " + strings.TrimSpace(rest)))
}

// watch 等程式結束。不等下一輪就更新，平常的 port 才能馬上放掉。
func (a *agent) watch(e *entry) {
	scan.WaitExit(a.ctx, e.process)
	a.mu.Lock()
	if a.known[e.process.PID] == e {
		delete(a.known, e.process.PID)
	}
	a.mu.Unlock()
	a.poke()
}

// track 更新程式開著的 port，還不知道是不是網站的就去問。呼叫前要先拿到鎖。
func (a *agent) track(e *entry, open map[int][]netip.Addr) {
	for n := range e.ports {
		if open[n] == nil {
			delete(e.ports, n)
		}
	}
	for n, addrs := range open {
		p := e.ports[n]
		if p == nil {
			p = &port{}
			e.ports[n] = p
			if wait := a.askAfter(e, n); wait > 0 {
				p.next = time.Now().Add(wait)
				time.AfterFunc(wait, a.poke)
			}
		}
		p.addrs = addrs
		if p.answer == silent && !p.asking && !time.Now().Before(p.next) {
			p.asking = true
			go a.ask(p, a.registry.Target(registry.Running{Addrs: addrs, Port: n}).Addrs)
		}
	}
}

// askAfter 是新看到的 port 要等多久才去問。有些程式只接一次連線，例如測試用的假主機，太早問會把那一次用掉。
// 確定是開發 server 的不用等，不然存檔就自動重開的後端，網域每次都會多斷幾秒。
func (a *agent) askAfter(e *entry, n int) time.Duration {
	if e.root != 0 || a.registry.Usual(n) {
		return 0
	}
	return a.registry.AskAfter()
}

func (a *agent) ask(p *port, addrs []string) {
	got := probe(a.ctx, addrs)
	a.mu.Lock()
	p.answer, p.asking, p.tried, p.next = got, false, true, time.Now().Add(2*time.Second)
	a.mu.Unlock()
	a.poke()
}

// running 選出代表這個程式的 port：給它的那一個優先，再來是 http，再來是號碼小的。
func (e *entry) running() (registry.Running, bool) {
	best := registry.Running{Process: e.process, Place: e.place, Look: e.look, Job: e.job, Given: e.root != 0}
	for n, p := range e.ports {
		// 前端的開發 server 第一次編譯可能要幾十秒，這段時間問什麼都不會回答，先當作是網站
		web := p.answer == plain || p.answer == secure || (p.answer == silent && p.tried && e.look.Front)
		if !web {
			continue
		}
		tls := p.answer == secure
		if n == e.want {
			best.Port, best.Addrs, best.TLS = n, p.addrs, tls
			break
		}
		if best.Port == 0 || (best.TLS && !tls) || (best.TLS == tls && n < best.Port) {
			best.Port, best.Addrs, best.TLS = n, p.addrs, tls
		}
	}
	return best, best.Port != 0
}
