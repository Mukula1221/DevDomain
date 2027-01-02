package host

import (
	"slices"
	"strings"
	"sync"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/events"
	"devdomain/internal/host/gate"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/runner"
	"devdomain/lang"
)

// visits 是有人打開沒在跑的專案，和太久沒有人用的。
type visits struct {
	mu      sync.Mutex
	waking  map[registry.At]bool // 正在準備啟動，還沒有列在 runner 裡
	resting map[registry.At]bool // 正在停掉
}

// claim 記下正在處理哪一份。已經有人在處理就回傳 false。
func claim(mu *sync.Mutex, set *map[registry.At]bool, at registry.At) bool {
	mu.Lock()
	defer mu.Unlock()
	if (*set)[at] {
		return false
	}
	if *set == nil {
		*set = map[registry.At]bool{}
	}
	(*set)[at] = true
	return true
}

func free(mu *sync.Mutex, set map[registry.At]bool, at registry.At) {
	mu.Lock()
	defer mu.Unlock()
	delete(set, at)
}

// visit 在有人要看沒在跑的專案時，照專案的設定把它開起來。回傳是不是正在啟動。
// page 是用瀏覽器打開網頁。網頁裡的程式在抓資料時不會啟動，不然留在別的分頁的舊網頁會一直把它打開。
func (a *agent) visit(at registry.At, page bool) bool {
	v, whole := &a.visits, registry.At{Project: at.Project, Copy: at.Copy}
	v.mu.Lock()
	waking := v.waking[whole]
	v.mu.Unlock()
	if waking {
		return true
	}
	if !page || !a.registry.Wakes(whole) || !claim(&v.mu, &v.waking, whole) {
		return false
	}
	go func() {
		defer free(&v.mu, v.waking, whole)
		a.wakeUp(at)
	}()
	return true
}

// wakeUp 啟動這一份，跟在畫面上按「啟動」一樣。
func (a *agent) wakeUp(at registry.At) {
	a.power.Lock()
	defer a.power.Unlock()
	by := chosen{By: events.Who(events.Visit).In(a.own()), who: events.Visit}
	list, err := a.plan(at.Project, at.Copy, nil)
	if err != nil { // 留下原因，畫面上才看得到。也才不會每次重新整理都再試一次
		if j := a.runner.Fail(runner.Spec{Project: at.Project, Copy: at.Copy, Server: at.Server}, err); a.diary.first(j.ID) {
			a.diary.failed(by.who, j)
		}
		a.syncJobs()
		return
	}
	others, _, _ := a.gather(a.registry.Together(at.Project))
	a.along(&by, a.registry.GroupOf(at.Project))
	a.launch(append(others, list...), by, false)
	a.apply()
}

// rest 停掉太久沒有人用的，每次檢查完都要呼叫。只停從 DevDomain 啟動的。
func (a *agent) rest(now time.Time) {
	limits := a.registry.Idles()
	if len(limits) == 0 {
		return
	}
	running := map[registry.At][]runner.Job{}
	for _, j := range a.runner.Jobs() {
		if !j.Failed && !j.Stopping {
			at := registry.At{Project: j.Project, Copy: j.Copy}
			running[at] = append(running[at], j)
		}
	}
	for at, jobs := range running {
		limit, err := config.ParseDuration(limits[at.Project])
		if limits[at.Project] == "" || err != nil { // 只有手動改檔案才會寫錯
			continue
		}
		if slices.ContainsFunc(jobs, func(j runner.Job) bool { return j.Waiting }) { // 安裝套件可能比時間限制還久
			continue
		}
		last, busy := a.lastUsed(at, jobs, running)
		if busy || now.Sub(last) < limit || !claim(&a.visits.mu, &a.visits.resting, at) {
			continue
		}
		var ids []string
		for _, j := range jobs {
			ids = append(ids, j.ID)
		}
		go func() { // 停下來要等一陣子，不能卡住檢查
			defer free(&a.visits.mu, a.visits.resting, at)
			a.memory.goneJobs(jobs)
			a.runner.StopWith(lang.T("閒置{time}，已自動停止", config.Amount(limits[at.Project])), ids...)
			for _, j := range jobs {
				a.diary.project(events.Self, events.Stopped, j.Project, lang.T("停止{server}，已閒置{time}", a.diary.call(placeOf(j)), config.Amount(limits[at.Project])))
			}
			a.poke()
		}()
	}
}

// lastUsed 是這一份最後一次有人用是什麼時候，busy 是現在還有人在用。剛啟動的從啟動的時候開始算。
// 會一起啟動它的專案有人用時也算，前端常常直接連後端的 port，那種連線這裡看不到。
func (a *agent) lastUsed(at registry.At, jobs []runner.Job, running map[registry.At][]runner.Job) (last time.Time, busy bool) {
	last, busy = a.gate.Used(at)
	for _, j := range jobs {
		if j.Began.After(last) {
			last = j.Began
		}
	}
	lean := a.registry.Lean(at.Project)
	for other := range running {
		if !slices.Contains(lean, other.Project) {
			continue
		}
		t, now := a.gate.Used(other)
		if busy = busy || now; t.After(last) {
			last = t
		}
	}
	return last, busy
}

// console 把網頁裡的錯誤寫進那個伺服器的 log。不是從 DevDomain 啟動的沒有 log。
func (a *agent) console(at registry.At, list []gate.Said) {
	var b strings.Builder
	for _, s := range list {
		text := s.Text
		switch s.Kind {
		case gate.Load:
			text = lang.T("載入失敗：{what}", s.Text).In(a.own())
		case gate.Promise:
			text = lang.T("沒有處理的 Promise：{what}", s.Text).In(a.own())
		}
		if s.Times > 1 {
			text = lang.T("{what}（重複{n}次）", text, s.Times).In(a.own())
		}
		b.WriteString(lang.T("[瀏覽器]").In(a.own()) + " " + text + "\n")
	}
	a.runner.Print(at.Project, at.Copy, at.Server, b.String())
}
