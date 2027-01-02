package host

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"devdomain/internal/host/containers"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/wsl"
)

const (
	lookSoonest = 2 * time.Second // 有人一直打開不認得的網域時，最快多久看一次
	restAfter   = 3               // docker 或 podman 連續失敗幾次之後，不用再那麼常試
	restFor     = time.Minute
	askTimes    = 10 // 沒有回答的 port 最多問幾次
	askSlowest  = time.Minute
)

// boxes 是 docker 和 podman 開的 container。
type boxes struct {
	wake     chan struct{} // 有人打開不認得的網域，或改了設定
	answered chan struct{} // 問到是不是網站了
	heard    func(engine string, live int, err error, began time.Time)

	looking sync.Mutex // 一次只看一輪，比較晚看到的才不會被比較早的蓋掉

	mu      sync.Mutex
	known   map[string]*box // 用 container 的編號找，重新建立之後編號會不一樣
	engines map[string]*engineState
}

type box struct {
	containers.Container
	since time.Time
	gone  time.Time // 什麼時候停掉的，還在跑是零
	held  bool      // 從 DevDomain 停掉的，留著才能再啟動
	asked map[int]*inquiry
}

// inquiry 是問某個對外的 port 是不是網站，問到哪裡了。
type inquiry struct {
	answer answer
	asking bool
	times  int
	next   time.Time
}

type engineState struct {
	failed int
	next   time.Time
}

func newBoxes() *boxes {
	return &boxes{wake: make(chan struct{}, 1), answered: make(chan struct{}, 1), known: map[string]*box{}, engines: map[string]*engineState{}}
}

func signal(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default: // 還沒處理上一次的，等一下會一起看
	}
}

// watchBoxes 定時看有哪些 container，直到 ctx 結束。
func (a *agent) watchBoxes() {
	b := a.boxes
	var last, next time.Time
	for a.ctx.Err() == nil {
		on, every, keep, wait := a.registry.Watching()
		if now := time.Now(); !on {
			b.forget()
			next = now.Add(every)
		} else if left := a.pause.left(); left > 0 {
			next = now.Add(left) // 這時候去看的話，沒有問的會當成都停了
		} else if !now.Before(next) {
			b.look(a.ctx, a.asks(), wait, a.wants)
			a.linuxes.holdBusy(a) // 有網站在跑的，網域才不會自己打不開
			if b.holding() {      // 要知道是不是已經被刪掉了
				a.takeStock(a.asks()...)
			}
			last = time.Now()
			next = last.Add(every)
		}
		b.expire(keep, func(id string) bool {
			list, _ := a.registry.Crates()
			return slices.ContainsFunc(list, func(c registry.Crate) bool { return c.ID == id })
		})
		soon := a.showBoxes()
		if soon.IsZero() || next.Before(soon) {
			soon = next
		}
		select {
		case <-a.ctx.Done():
		case <-b.answered:
		case <-b.wake:
			next = last.Add(lookSoonest)
		case <-time.After(time.Until(soon)):
		}
	}
}

// engines 是要去問哪幾個指令。整體測試時沒有說要認哪些 container，就都不看。
func (a *agent) engines() []string {
	if a.o.Only != "" && a.o.OnlyContainers == "" {
		return nil
	}
	out := slices.Clone(a.o.Engines)
	for _, distro := range a.linuxes.running(a) {
		out = append(out, wsl.Engines(distro)...)
	}
	return out
}

// asks 是定時看的時候要問哪幾個。WSL 裡沒有東西在跑的少問一點，它才關得掉。
func (a *agent) asks() []string {
	return slices.DeleteFunc(a.engines(), func(e string) bool {
		_, distro := wsl.Split(e)
		return distro != "" && !a.linuxes.due(e)
	})
}

// wants 是這個 container 要不要認。
func (a *agent) wants(c containers.Container) bool { return c.Name != a.o.Container && a.named(c.Name) }

// named 是名稱在不在說好的範圍裡，沒有說就全部都是。
func (a *agent) named(name string) bool {
	return a.o.OnlyContainers == "" || slices.ContainsFunc(strings.Split(a.o.OnlyContainers, ","), func(prefix string) bool { return strings.HasPrefix(name, prefix) })
}

// look 同時問每個指令，再比對有哪些出現和停掉了。
func (b *boxes) look(ctx context.Context, programs []string, wait time.Duration, wants func(containers.Container) bool) {
	b.looking.Lock()
	defer b.looking.Unlock()
	type answer struct {
		list []containers.Container
		err  error
	}
	answers := make([]*answer, len(programs)) // 失敗很多次、先不問的是 nil
	var wg sync.WaitGroup
	for i, program := range programs {
		if !b.due(program) {
			continue
		}
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, wait)
			defer cancel()
			list, err := containers.List(ctx, program)
			answers[i] = &answer{list, err}
		})
	}
	began := time.Now()
	wg.Wait()
	if ctx.Err() != nil {
		return
	}
	for i, got := range answers {
		if got != nil {
			live := slices.DeleteFunc(slices.Clone(got.list), func(c containers.Container) bool { return !wants(c) })
			b.heard(programs[i], len(live), got.err, began)
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	now, up, unsure := time.Now(), map[string]bool{}, map[string]bool{}
	for i, program := range programs {
		got, state := answers[i], b.engines[program]
		switch {
		case got == nil:
		case got.err != nil:
			state.failed++
			missing := errors.Is(got.err, containers.ErrMissing)
			unsure[program] = state.failed == 1 && !missing // 電腦忙的時候偶爾會慢，先照上次的
			if missing || state.failed >= restAfter {
				state.next = now.Add(restFor)
			}
		default:
			state.failed = 0
			for _, c := range got.list {
				if !up[c.ID] && wants(c) { // docker 指令可能就是 podman，兩邊看到的一樣
					up[c.ID] = true
					b.meet(c, now)
				}
			}
		}
	}
	for id, x := range b.known {
		if !up[id] && x.gone.IsZero() && !unsure[x.Engine] {
			x.gone = now
		}
	}
}

func (b *boxes) due(program string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.engines[program] == nil {
		b.engines[program] = &engineState{}
	}
	return !time.Now().Before(b.engines[program].next)
}

// meet 記下在跑的 container。停掉又開起來時 port 換了的要重新問，沒換就照上次的，不然會從清單上消失一下。
func (b *boxes) meet(c containers.Container, now time.Time) {
	if old := b.known[c.ID]; old != nil && (old.gone.IsZero() || reflect.DeepEqual(old.Ports, c.Ports)) {
		old.Container, old.gone, old.held = c, time.Time{}, false
		return
	}
	b.known[c.ID] = &box{Container: c, since: now, asked: map[int]*inquiry{}}
}

// same 是同一個 container 重新建立的，或停掉又開起來的。
func (b *boxes) same(x *box, ok func(*box) bool) bool {
	for _, y := range b.known {
		if y != x && y.Name == x.Name && y.Engine == x.Engine && ok(y) {
			return true
		}
	}
	return false
}

// expire 拿掉停了很久的，和重新建立之後舊的那一個。不是網站的停掉就不用留。
func (b *boxes) expire(keep time.Duration, there func(id string) bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	back := func(y *box) bool { _, _, web := y.site(); return web && y.gone.IsZero() }
	for id, x := range b.known {
		if _, _, web := x.site(); !x.gone.IsZero() && (!web || (x.held && !there(id)) || (!x.held && time.Since(x.gone) >= keep) || b.same(x, back)) {
			delete(b.known, id)
		}
	}
}

// hold 讓從 DevDomain 停掉的留在清單上，直到 container 被刪掉。
func (b *boxes) hold(engine string, names []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, x := range b.known {
		if x.Engine == engine && slices.Contains(names, x.Name) {
			x.held = true
		}
	}
}

func (b *boxes) forget() {
	b.mu.Lock()
	defer b.mu.Unlock()
	clear(b.known)
	clear(b.engines)
}

// site 是代表這個 container 的 port：照順序第一個是網站的，http 的優先。
func (x *box) site() (p containers.Port, tls, ok bool) {
	for _, want := range []answer{plain, secure} {
		for _, p := range x.Asks() {
			if q := x.asked[p.Outside]; q != nil && q.answer == want {
				return p, want == secure, true
			}
		}
	}
	return p, false, false
}

// showBoxes 去問還不知道是不是網站的 port，再把現在有的交給 registry。soon 是最近一次還要再問的時間，沒有是零。
func (a *agent) showBoxes() (soon time.Time) {
	b, wait := a.boxes, a.registry.AskAfter()
	b.mu.Lock()
	list := []registry.Box{}
	for _, x := range b.known {
		if x.gone.IsZero() {
			for _, p := range x.Asks() {
				if at := a.askBox(x, p, wait); !at.IsZero() && (soon.IsZero() || at.Before(soon)) {
					soon = at
				}
			}
		}
		p, tls, ok := x.site()
		if wrong := x.Wrong(); ok || wrong != nil {
			list = append(list, registry.Box{Name: x.Name, Image: x.Image, Engine: x.Engine, Domains: x.Domains(), Chosen: x.Chosen(), Port: p.Outside, Inside: p.Inside, Addrs: p.Hosts, TLS: tls, Running: x.gone.IsZero(), Wrong: wrong})
		}
	}
	b.mu.Unlock()
	a.registry.SetContainers(list)
	a.unshareGone()
	return soon
}

// askBox 該問的時候去問這個 port 是不是網站，還不用問的回傳什麼時候再來。呼叫前要先拿到鎖。
func (a *agent) askBox(x *box, p containers.Port, wait time.Duration) (later time.Time) {
	q := x.asked[p.Outside]
	if q == nil {
		q = &inquiry{next: x.since.Add(wait)}
		if a.boxes.same(x, func(y *box) bool { _, _, web := y.site(); return web }) { // 只是重新建立，不用再等
			q.next = x.since
		}
		x.asked[p.Outside] = q
	}
	if q.asking || (q.answer != silent && q.answer != closed) || q.times >= askTimes {
		return later
	}
	if time.Now().Before(q.next) {
		return q.next
	}
	q.asking = true
	go func() {
		got := probe(a.ctx, a.registry.Published(p.Hosts, p.Outside))
		a.boxes.mu.Lock()
		q.answer, q.asking, q.times = got, false, q.times+1
		q.next = time.Now().Add(min(askSlowest, time.Second<<q.times)) // 2 秒、4 秒、8 秒……
		a.boxes.mu.Unlock()
		signal(a.boxes.answered)
	}()
	return later
}

// holding 是有沒有從 DevDomain 停掉、還留在清單上的。
func (b *boxes) holding() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, x := range b.known {
		if x.held && !x.gone.IsZero() {
			return true
		}
	}
	return false
}
