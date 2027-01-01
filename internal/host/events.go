package host

import (
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"devdomain/internal/events"
	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/runner"
	"devdomain/lang"
)

// restarting 是停掉多久以內又開起來，當成重新啟動，不用記。存檔就自動重開的後端，每次存檔都會這樣。
const restarting = 5 * time.Second

// diary 記下這台電腦上發生的事。使用者做的在做的時候就記，自己發生的靠比對前後。
type diary struct {
	log *events.Log
	reg *registry.Registry

	mu     sync.Mutex
	began  time.Time
	known  map[string]registry.Glance // 上次看到的專案
	others map[registry.Other]*visit
	jobs   map[string]bool // 已經記過失敗的，用 runner 的編號
}

// visit 是一個不是從 DevDomain 啟動的 server 從出現到停掉。
type visit struct {
	since, seen time.Time
	told        bool
}

func newDiary(o control.Options, reg *registry.Registry) *diary {
	log := events.Open(o.Path("events.jsonl"), false, func() events.Limits {
		size, keep := reg.EventLimits()
		return events.Limits{Size: size, Keep: keep}
	})
	return &diary{log: log, reg: reg, began: time.Now(), known: map[string]registry.Glance{}, others: map[registry.Other]*visit{}, jobs: map[string]bool{}}
}

// note 寫不進去不影響已經做好的事，只留在自己的記錄裡。
func (d *diary) note(by string, e events.Event) {
	e.By = by
	if err := d.log.Add(e); err != nil {
		logf("無法寫入事件：{why}", err)
	}
}

func (d *diary) opened(version string) {
	d.note(events.Self, events.Event{Kind: events.App, Say: lang.T("背景程式{version}啟動", version)})
}

func (d *diary) closed() {
	d.note(events.Self, events.Event{Kind: events.App, Say: lang.T("背景程式停止")})
}

// project 是跟某個專案或裡面的 server 有關的事。
func (d *diary) project(by, kind, id string, say *lang.Text) {
	d.note(by, events.Event{Kind: kind, Project: id, Say: say, Bad: kind == events.Crashed || kind == events.Failed})
}

// call 是怎麼稱呼這個 server。
func (d *diary) call(at registry.Other) *lang.Text { return d.reg.Call(at.Project, at.Copy, at.Server) }

// look 比對專案和在別的地方開的 server，每次檢查完都要呼叫。
func (d *diary) look(now time.Time) {
	list, enough, settle := d.reg.Glance()
	d.mu.Lock()
	defer d.mu.Unlock()
	// 剛開起來時看到的是本來就在的，過一下才會全部認出來
	fresh := now.Sub(d.began) <= settle
	running := map[registry.Other]bool{}
	for _, g := range list {
		if g.Kept {
			old, was := d.known[g.ID]
			switch {
			case !was && !fresh:
				d.project(events.Self, events.Added, g.ID, lang.T("偵測到專案{name}", g.Name))
			case was && old.Choice != "" && g.Choice == "" && g.Up && g.Now != old.Choice: // 選的那一份停掉一陣子了
				d.project(events.Self, events.Switched, g.ID, lang.T("{name}改用{copy}", g.Name, registry.CopyTitle(g.Now)))
			}
			d.known[g.ID] = g
		}
		for _, x := range g.Others {
			running[x] = true
			v := d.others[x]
			if v == nil {
				v = &visit{since: now, told: fresh}
				d.others[x] = v
			}
			v.seen = now
			if !v.told && now.Sub(v.since) >= enough {
				v.told = true
				e := events.Event{At: v.since, Kind: events.Started, Project: x.Project, Say: lang.T("{server}已在其他地方啟動", d.call(x))}
				if x.Given {
					e.Say = lang.T("使用 devdomain run 啟動{server}", d.call(x))
				}
				d.note(outsider(x), e)
			}
		}
	}
	for x, v := range d.others {
		if running[x] || now.Sub(v.seen) < restarting {
			continue
		}
		if v.told {
			d.note(outsider(x), events.Event{At: v.seen, Kind: events.Stopped, Project: x.Project, Say: lang.T("{server}已停止", d.call(x))})
		}
		delete(d.others, x)
	}
}

func outsider(x registry.Other) string {
	if x.Given {
		return events.Command
	}
	return events.Outside
}

// told 是使用者從 DevDomain 停掉、已經記過的，不用再記一次停掉了。
func (d *diary) told(at registry.Other) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.others, at)
}

// seen 記住使用者剛改過的樣子，下次比對才不會以為是自己變的。
func (d *diary) seen(id string) {
	list, _, _ := d.reg.Glance()
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.known, id)
	if i := slices.IndexFunc(list, func(g registry.Glance) bool { return g.ID == id }); i >= 0 {
		d.known[id] = list[i]
	}
}

func placeOf(j runner.Job) registry.Other {
	return registry.Other{Project: j.Project, Copy: j.Copy, Server: j.Server}
}

// first 是不是第一次記這個 job 失敗。
func (d *diary) first(job string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	was := d.jobs[job]
	d.jobs[job] = true
	return !was
}

// ended 記下從 DevDomain 啟動，但是自己結束的。now 是現在有哪些，jobs 可能是剛才的。
func (d *diary) ended(jobs []runner.Job, now func() []runner.Job) {
	for _, j := range jobs {
		if j.Failed && d.first(j.ID) {
			d.failed(events.Self, j)
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	left := now()
	for id := range d.jobs {
		if !slices.ContainsFunc(left, func(j runner.Job) bool { return j.ID == id }) {
			delete(d.jobs, id)
		}
	}
}

func (d *diary) failed(by string, j runner.Job) {
	if j.Project == "" { // 群組裡的 container
		n := registry.FromRef(j.Server)
		d.note(by, events.Event{Kind: events.Failed, Bad: true, Crate: n.Key(), Say: lang.T("container {name}啟動失敗：{why}", n.Title(), j.Why)})
		return
	}
	server := d.call(placeOf(j))
	e := events.Event{Kind: events.Failed, Bad: true, Project: j.Project, Server: j.Server, Run: j.Run}
	switch {
	case j.Why != nil:
		e.Say = lang.T("{server}啟動失敗：{why}", server, j.Why)
	case j.Ready:
		e.Kind, e.Say = events.Crashed, lang.T("{server}異常停止（結束代碼{code}）", server, j.Code)
	default:
		e.Say = lang.T("{server}啟動失敗（結束代碼{code}）", server, j.Code)
	}
	d.note(by, e)
}

func (d *diary) ready(j runner.Job) {
	took := max(0.1, time.Since(j.Began).Seconds())
	d.project(events.Self, events.Ready, j.Project, lang.T("{server}已就緒，耗時{seconds}秒", d.call(placeOf(j)), strconv.FormatFloat(took, 'f', 1, 64)))
}

// who 是誰要求的。ai 是替使用者操作的 AI 工具。
func who(r *http.Request, ai string) string {
	if ai != "" {
		return events.AI(ai)
	}
	return control.ByWho(r)
}

// happened 給管理程式讀事件，語言照對方要的。
func (a *agent) happened(r *http.Request) (any, error) {
	q := r.URL.Query()
	after, _ := strconv.ParseInt(q.Get("after"), 10, 64) // 沒寫或看不懂就從頭開始
	limit, err := strconv.Atoi(q.Get("limit"))
	if err != nil || limit < 1 || limit > 10_000 {
		limit = 500
	}
	list, err := a.diary.log.Read(after, limit, q.Get("oldest") != "")
	if err != nil {
		return nil, err
	}
	out := control.Events{Entries: []events.Entry{}, Next: after}
	for _, e := range list {
		out.Entries, out.Next = append(out.Entries, e.Said(a.speaks(r))), e.N
	}
	return out, nil
}
