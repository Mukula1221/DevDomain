package host

import (
	"errors"
	"io"
	"slices"
	"sync"
	"time"

	"devdomain/internal/host/containers"
	"devdomain/internal/host/control"
	"devdomain/internal/host/runner"
	"devdomain/internal/host/wsl"
)

// linuxes 是這台 Windows 上的 WSL。
// 裡面沒有人用時，大約 15 秒就會自己關掉，container 也會跟著停。在裡面執行任何指令都會把它打開，或讓它晚一點關。
// 所以平常只問開著的，裡面沒有東西在跑的少問一點。從 DevDomain 啟動的，接一條連線讓它一直開著。
type linuxes struct {
	installed func() []string
	mu        sync.Mutex
	at        time.Time
	up        []string
	busy      map[string]bool      // 哪些指令看到有 container 在跑
	failed    map[string]int       // 連續失敗幾次
	rest      map[string]time.Time // 哪些指令什麼時候之後再問
	held      map[string]*line
}

// line 是接著的一條連線。
type line struct {
	io.Closer
	since time.Time
}

func newLinuxes(o control.Options) *linuxes {
	installed := o.Linuxes
	switch {
	case o.Only != "" && o.OnlyContainers == "": // 跟 engines 一樣，整體測試時不看使用者的
		installed = func() []string { return nil }
	case installed == nil:
		installed = wsl.Installed
	}
	return &linuxes{installed: installed, busy: map[string]bool{}, failed: map[string]int{}, rest: map[string]time.Time{}, held: map[string]*line{}}
}

// lookAgain 是最快多久看一次有哪些開著。
const lookAgain = time.Second

// running 是哪幾個開著。
func (l *linuxes) running(a *agent) []string {
	installed := l.installed()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(installed) == 0 {
		l.up = nil
	} else if time.Since(l.at) >= lookAgain {
		l.up, l.at = wsl.Running(a.ctx, installed, runner.Hide), time.Now()
		for _, distro := range installed { // 關掉的全部忘掉，重新打開的可能多裝了什麼
			if slices.Contains(l.up, distro) {
				continue
			}
			for _, name := range wsl.Engines(distro) {
				delete(l.rest, name)
				delete(l.busy, name)
				delete(l.failed, name)
			}
		}
	}
	return slices.Clone(l.up)
}

// has 是有沒有裝。
func (l *linuxes) has(distro string) bool { return slices.Contains(l.installed(), distro) }

// asleep 是裝了、但是現在關著的。
func (l *linuxes) asleep(a *agent) []string {
	up := l.running(a)
	return slices.DeleteFunc(slices.Clone(l.installed()), func(d string) bool { return slices.Contains(up, d) })
}

// due 是現在可不可以問。
func (l *linuxes) due(engine string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return !time.Now().Before(l.rest[engine])
}

// heard 記下問到什麼。live 是有幾個 container 在跑，began 是什麼時候問的。
func (l *linuxes) heard(engine string, live int, err error, began time.Time) {
	_, distro := wsl.Split(engine)
	if distro == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.at = time.Time{} // 問過就會打開
	if err != nil && !errors.Is(err, containers.ErrMissing) {
		if l.failed[engine]++; l.failed[engine] < restAfter { // 電腦忙的時候偶爾會慢，先照上次的
			return
		}
	} else {
		delete(l.failed, engine)
	}
	l.busy[engine] = live > 0
	delete(l.rest, engine)
	if live == 0 { // 沒有裝、沒有打開的也一樣
		l.rest[engine] = time.Now().Add(restFor)
	}
	if in := l.held[distro]; in != nil && in.since.Before(began) && !slices.ContainsFunc(wsl.Engines(distro), func(e string) bool { return l.busy[e] }) {
		in.Close()
		delete(l.held, distro)
	}
}

// hold 讓這個指令所在的 WSL 一直開著，直到裡面沒有東西在跑。
func (l *linuxes) hold(engine string) {
	_, distro := wsl.Split(engine)
	if distro == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.held[distro] != nil {
		return
	}
	in, ended, err := wsl.Hold(distro, runner.Hide)
	if err != nil {
		logf("{why}", err)
		return
	}
	held := &line{in, time.Now()}
	l.held[distro] = held
	go func() { // 使用者自己關掉 WSL 的話，下次要重新接
		<-ended
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.held[distro] == held {
			delete(l.held, distro)
		}
	}()
}

// holdBusy 讓有東西在跑的都一直開著。使用者自己關掉的不能又打開，所以先看一次有哪些開著。
func (l *linuxes) holdBusy(a *agent) {
	l.running(a)
	l.mu.Lock()
	var on []string
	for engine, busy := range l.busy {
		if busy {
			on = append(on, engine)
		}
	}
	l.mu.Unlock()
	for _, engine := range on {
		l.hold(engine)
	}
}

// holding 是哪幾個現在接著連線。
func (l *linuxes) holding() (out []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for distro := range l.held {
		out = append(out, distro)
	}
	return out
}

// close 全部放開。
func (l *linuxes) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for distro, in := range l.held {
		in.Close()
		delete(l.held, distro)
	}
}
