package host

import (
	"context"
	"net/http"
	"slices"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/events"
	"devdomain/internal/host/containers"
	"devdomain/internal/host/project"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/runner"
	"devdomain/internal/reply"
	"devdomain/lang"
)

// forever 是不管等多久都算。
const forever = registry.Forever

// queued 是排隊中的 server 或 container，輪到時要用到的事。
type queued struct {
	start registry.Start
	env   []string
	who   string
	again bool
	back  bool   // 恢復上次執行中的
	busy  bool   // 還在複製檔案或安裝套件
	told  string // log 最後寫的是在等誰，一樣的不用再寫

	need *registry.Need // 群組裡的 container，不是的話是 nil
	stop context.CancelFunc
	done chan struct{} // 啟動完，或已經取消
}

// held 是 j 還要等哪幾個，stuck 是其中有啟動失敗、要等使用者處理的。
// 只等同一次啟動裡前面幾步的，和更早就開始啟動的。編號和步驟只會往前比，所以不可能互相等。
func held(j runner.Job, all []runner.Job, step func(group, project, server string) int, now func(project string) string, limit time.Duration, at time.Time) (waits []runner.Job, stuck bool) {
	if j.Group == "" {
		return nil, false
	}
	mine := step(j.Group, j.Project, j.Server)
	for _, x := range all {
		if s := step(j.Group, x.Project, x.Server); s == 0 || s >= mine || x.Ready || x.Stopping {
			continue
		}
		together := x.Turn == j.Turn && x.Group == j.Group
		switch {
		case !together && x.Turn >= j.Turn:
			continue
		case x.Project == j.Project && x.Copy != j.Copy:
			continue
		case x.Project != j.Project && !together && x.Copy != now(x.Project):
			continue
		case x.Failed:
			stuck = true
		case !x.Waiting && at.Sub(x.Began) >= limit:
			continue
		}
		waits = append(waits, x)
	}
	slices.SortStableFunc(waits, func(x, y runner.Job) int { // 重試的會排到最後，畫面上還是照步驟寫
		return step(j.Group, x.Project, x.Server) - step(j.Group, y.Project, y.Server)
	})
	return waits, stuck
}

// waitsFor 看好現在的狀態，再用來問每個排隊中的在等誰。
func (a *agent) waitsFor(jobs []runner.Job) func(j runner.Job, limit time.Duration) (waits []runner.Job, stuck bool) {
	current := map[string]string{}
	list, _, _ := a.registry.Glance()
	for _, g := range list {
		current[g.ID] = registry.CopyName(g.Now)
	}
	now := time.Now()
	return func(j runner.Job, limit time.Duration) ([]runner.Job, bool) {
		return held(j, jobs, a.registry.StepOf, func(id string) string { return current[id] }, limit, now)
	}
}

// proceed 執行輪到的。有伺服器就緒、失敗、停掉，或改了順序之後都要呼叫，每輪檢查完也會看，才等得到時間到。
func (a *agent) proceed() {
	a.round.Lock() // 還沒記下是誰開的之前，不能去檢查
	defer a.round.Unlock()
	a.takeTurns()
}

// takeTurns 要先拿到 round。
func (a *agent) takeTurns() {
	a.forgive()
	jobs := a.runner.Jobs()
	if !slices.ContainsFunc(jobs, func(j runner.Job) bool { return j.Waiting }) {
		return
	}
	limit, said := a.registry.StartWait()
	waitsFor := a.waitsFor(jobs)
	for _, j := range jobs {
		a.mu.Lock()
		q := a.queue[j.ID]
		busy := q != nil && q.busy
		a.mu.Unlock()
		if !j.Waiting || q == nil || busy {
			continue
		}
		if waits, _ := waitsFor(j, limit); len(waits) > 0 {
			a.tell(j, q, waits)
			continue
		}
		if late, _ := waitsFor(j, forever); len(late) > 0 {
			a.runner.Note(j.ID, lang.T("{names}超過{time}仍未就緒，先啟動", a.callAll(j, late), config.Amount(said)))
		}
		if q.need != nil {
			a.fetch(j.ID, q)
			continue
		}
		a.begin(j, q)
	}
	a.syncJobs()
}

// forgive 拿掉已經不算失敗的 container：在別的地方打開了，或已經不在群組裡。
func (a *agent) forgive() {
	for _, j := range a.runner.Jobs() {
		if j.Project != "" || !j.Failed {
			continue
		}
		n := registry.FromRef(j.Server)
		if _, used := a.registry.Stored(n); !used || a.registry.StateOf(n).State == containers.Running {
			a.runner.Clear(j.ID)
		}
	}
}

// tell 在 log 寫下在等誰，換了人才寫。
func (a *agent) tell(j runner.Job, q *queued, waits []runner.Job) {
	text := lang.T("等待{names}就緒", a.callAll(j, waits))
	if said := text.String(); said != q.told {
		q.told = said
		a.runner.Note(j.ID, text)
	}
}

func (a *agent) callAll(j runner.Job, list []runner.Job) lang.Words {
	var out lang.Words
	for _, x := range list {
		out = append(out, a.registry.CallFrom(j.Project, x.Project, x.Server))
	}
	return out
}

// begin 真的執行。給 server 的 port 到這時候才挑，太早挑的話可能被別的程式拿走。
func (a *agent) begin(j runner.Job, q *queued) {
	err := func() error {
		port, err := a.freePort()
		if err != nil {
			return err
		}
		line := project.Prepare(q.start.Folder, q.start.Command, port, q.start.Usual)
		return a.runner.Run(j.ID, line.Command, append(line.Env, q.env...), port)
	}()
	a.mu.Lock()
	delete(a.queue, j.ID)
	a.mu.Unlock()
	if err != nil {
		a.runner.GiveUp(j.ID, 0, err) // 剛好被停掉的話，這裡什麼都不會做
		return
	}
	job, ok := a.runner.Job(j.ID)
	if !ok {
		return
	}
	switch server := a.diary.call(placeOf(job)); {
	case q.again:
		a.diary.project(q.who, events.Restarted, job.Project, lang.T("重新啟動{server}", server))
	case q.back:
		a.diary.project(q.who, events.Started, job.Project, lang.T("恢復{server}", server))
	default:
		a.diary.project(q.who, events.Started, job.Project, lang.T("啟動{server}", server))
	}
	a.follow(job, q.start.Place)
}

// skip 讓等待中的不再等前面的。
func (a *agent) skip(r *http.Request) error {
	var b chosen
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	ids, _ := a.jobs(b)
	for _, j := range a.runner.Jobs() {
		if j.Waiting && slices.Contains(ids, j.ID) {
			a.runner.Free(j.ID)
		}
	}
	a.proceed()
	return nil
}
