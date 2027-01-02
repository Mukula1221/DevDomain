package host

import (
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/events"
	"devdomain/internal/host/containers"
	"devdomain/internal/host/control"
	"devdomain/internal/host/project"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/runner"
	"devdomain/internal/host/scan"
	"devdomain/internal/host/sdk"
	"devdomain/internal/host/view"
	"devdomain/internal/reply"
	"devdomain/lang"
)

// launched 是用 DevDomain 給的 port 開起來的 server。底下開的程式都算同一個。
type launched struct {
	job     string // runner 的編號。用 devdomain run 開的是空白
	port    int
	started int64
	place   project.Place
}

// syncJobs 把 runner 的狀態告訴 registry。
func (a *agent) syncJobs() {
	a.syncing.Lock() // 兩邊同時做的話，舊的可能蓋掉新的，畫面就一直停在「啟動中」
	defer a.syncing.Unlock()
	jobs := a.runner.Jobs()
	out := make([]registry.Job, len(jobs))
	limit, _ := a.registry.StartWait()
	waitsFor := a.waitsFor(jobs)
	for i, j := range jobs {
		out[i] = registry.Job{ID: j.ID, Project: j.Project, Copy: j.Copy, Server: j.Server, Stopping: j.Stopping, Failed: j.Failed, Ready: j.Ready, Logged: j.Run != "", Code: j.Code, Lines: j.Lines, Why: j.Why, Waiting: j.Waiting, Group: j.Group}
		if j.Waiting {
			var waits []runner.Job
			waits, out[i].Stuck = waitsFor(j, limit)
			for _, x := range waits {
				if out[i].Stuck && !x.Failed { // 有失敗的時候只寫失敗的，其他的也是在等它
					continue
				}
				out[i].For = append(out[i].For, registry.At{Project: x.Project, Copy: x.Copy, Server: x.Server})
			}
		}
	}
	a.registry.SetJobs(out)
	a.diary.ended(jobs, a.runner.Jobs)
	a.mu.Lock()
	defer a.mu.Unlock()
	active := map[string]bool{}
	for _, j := range a.runner.Jobs() { // 要重新問。用上面那一份的話，剛剛才啟動的不在裡面，會被清掉，一直停在啟動中
		active[j.ID] = !j.Failed
	}
	for pid, l := range a.launched {
		if l.job != "" && !active[l.job] {
			delete(a.launched, pid)
		}
	}
	for id, q := range a.queue {
		if !active[id] {
			if q.stop != nil {
				q.stop()
			}
			delete(a.queue, id)
		}
	}
}

// findPort 找一個空的 port。只在 127.0.0.1 上找，Windows 才不會跳出防火牆詢問。
func findPort(taken func(port int) bool) (int, error) {
	var held []net.Listener // 先拿著不能用的，才不會一直拿到同一個
	defer func() {
		for _, l := range held {
			l.Close()
		}
	}()
	for range 200 {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return 0, lang.T("找不到可用的 port：{why}", err)
		}
		held = append(held, l)
		port := l.Addr().(*net.TCPAddr).Port
		if taken(port) {
			continue
		}
		if v6, err := net.Listen("tcp", "[::1]:"+strconv.Itoa(port)); err == nil {
			v6.Close()
		} else if other, err := net.Listen("tcp", "[::1]:0"); err == nil { // 這台有 IPv6，只是這個 port 被用掉了
			other.Close()
			continue
		}
		return port, nil
	}
	return 0, lang.T("找不到可用的 port")
}

func (a *agent) freePort() (int, error) {
	given := map[int]bool{} // 剛給出去、還沒開起來的
	for _, j := range a.runner.Jobs() {
		given[j.Port] = true
	}
	return findPort(func(port int) bool { return given[port] || a.registry.Usual(port) || a.edge.Uses(port) })
}

// ready 是啟動之前先查好的事。problem 是不能啟動的原因。
type ready struct {
	sdk.Ready
	problem error
}

func (a *agent) prepare(s registry.Start) (out ready) {
	if s.Problem != nil {
		out.problem = s.Problem
		return out
	}
	if why := project.NotInstalled(s.Folder, s.Root, s.Command); why != nil && !a.installs(s) {
		out.problem = why
		if _, _, ok := project.Installer(s.Folder, s.Root); ok {
			out.problem = reply.New(registry.NoPackages, "", why)
		}
		return out
	}
	base, err := runner.Environment()
	if err == nil {
		out.Ready, err = sdk.Prepare(a.ctx, base, sdk.Launch{Folder: s.Folder, Root: s.Root, Command: s.Command, Env: s.Env})
	}
	if err != nil {
		out.problem = err
	}
	return out
}

// launch 啟動這幾個 server，要等別人的先排隊。開不起來的會列在失敗裡，回傳有開起來或在排隊的是哪些專案。again 是重新啟動。
func (a *agent) launch(list []registry.Start, c chosen, again bool) (up []string) {
	picked := make([]ready, len(list))
	for i, s := range list { // 要執行好幾個工具來問版本，不能佔著鎖
		if c.Install && s.Project == c.Project { // 只裝這一次
			s.Install = true
			list[i] = s
		}
		picked[i] = a.prepare(s)
	}
	a.round.Lock() // 還沒記下是誰開的之前，不能去檢查
	defer a.round.Unlock()
	wait, runs, size := a.registry.Limits()
	note := ""
	if c.By != "" {
		note = lang.T("（{client}啟動的）", c.By).In(a.own())
	}
	if c.turn == 0 {
		c.turn = a.runner.NextTurn()
	}
	fail := func(spec runner.Spec, why error) {
		if j := a.runner.Fail(spec, why); a.diary.first(j.ID) {
			a.diary.failed(c.who, j)
		}
	}
	for _, n := range c.needs {
		job, err := a.runner.Queue(runner.Spec{Server: n.Ref(), Group: c.group, Turn: c.turn}, runner.Limits{Wait: wait})
		if err != nil { // 別的群組也在啟動同一個，等那一次就好
			continue
		}
		a.mu.Lock()
		a.queue[job.ID] = &queued{who: c.who, need: &n}
		a.mu.Unlock()
	}
	var ids []string
	for i, s := range list {
		spec := runner.Spec{Project: s.Project, Copy: s.Copy, Server: s.Server, Folder: s.Folder, Log: filepath.Join(a.o.Path("logs"), s.Log), Note: note, Group: c.group, Turn: c.turn}
		if using := picked[i].Using; using != nil {
			spec.Note = lang.Sentences(a.own(), lang.T("（用{version}）", using).In(a.own()), note)
		}
		if why := picked[i].problem; why != nil {
			fail(spec, why)
			continue
		}
		job, err := a.runner.Queue(spec, runner.Limits{Wait: wait, Runs: runs, Size: size})
		if err != nil {
			fail(spec, err)
			continue
		}
		a.mu.Lock()
		first := a.lacks(s)
		q := &queued{start: s, env: picked[i].Env, who: c.who, again: again, back: c.back, busy: first.any()}
		a.queue[job.ID] = q
		a.mu.Unlock()
		if first.any() {
			go a.makeReady(job.ID, q, first)
		}
		ids = append(ids, job.ID)
	}
	a.takeTurns() // 全部排好才看，不然先排的會以為沒有人要等
	a.syncJobs()
	for _, id := range ids {
		if j, ok := a.runner.Job(id); ok && !j.Failed {
			up = append(up, j.Project)
		}
	}
	return up
}

// follow 記下 server 是誰開的，之後看到的 port 才認得出來。
func (a *agent) follow(job runner.Job, place project.Place) {
	at, _ := scan.Started(job.PID)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.launched[job.PID] = launched{job.ID, job.Port, at, place}
}

// chosen 是使用者要操作哪一份的哪幾個 server。沒寫 server 就是全部。
type chosen struct {
	Project, Copy string
	Servers       []string
	By            string // 替使用者操作的 AI 工具。使用者自己操作時是空白
	Install       bool   // 缺少套件時先安裝，只有這一次

	who   string          // 記在事件裡的，是誰做的
	group string          // 照哪個群組的順序，空白是不用等別人
	needs []registry.Need // 要一起啟動的 container
	turn  int             // 第幾次啟動，0 是還沒拿編號
	back  bool            // 恢復上次執行中的
}

// along 照群組的順序啟動，還沒開的 container 也一起。
func (a *agent) along(c *chosen, group string) {
	g, ok := a.registry.Group(group)
	if !ok {
		return
	}
	c.group = group
	a.setOpen(group, true)
	a.recount(g)
	for _, x := range g.Containers {
		if a.registry.StateOf(x.Need).State != containers.Running {
			c.needs = append(c.needs, x.Need)
		}
	}
}

func (a *agent) stopJobs(c chosen, ids ...string) {
	if c.By == "" {
		a.runner.Stop(ids...)
	} else {
		a.runner.StopWith(lang.T("{client}已停止", c.By), ids...)
	}
}

// jobs 找出從 DevDomain 啟動、還在跑的。
func (a *agent) jobs(c chosen) (ids, servers []string) {
	copy := registry.CopyName(c.Copy)
	for _, j := range a.runner.Jobs() {
		if !j.Failed && j.Project == c.Project && j.Copy == copy && (len(c.Servers) == 0 || slices.Contains(c.Servers, j.Server)) {
			ids, servers = append(ids, j.ID), append(servers, j.Server)
		}
	}
	return ids, servers
}

// gather 找出這幾個專案要啟動哪些 server，每個專案用目前使用的那一份。已經在跑的，或是開關關掉的，不用理。
// 不能啟動的也放在 list 裡，會記成啟動失敗，後面幾步才會等它。
func (a *agent) gather(ids []string) (list []registry.Start, also []string, skipped []reply.Error) {
	projects := a.registry.State().Projects
	for _, id := range ids {
		i := slices.IndexFunc(projects, func(p registry.ProjectState) bool { return p.ID == id })
		if i < 0 || projects[i].Off || (len(projects[i].Missing) == 0 && !projects[i].Gone) {
			continue
		}
		p := projects[i]
		if all, err := a.registry.PlanAll(p.ID, p.Now, nil); err == nil {
			list = append(list, slices.DeleteFunc(all, func(s registry.Start) bool { return s.Problem == nil })...)
		}
		if got, err := a.registry.Plan(p.ID, p.Now, nil); err != nil {
			_, why, _ := reply.Fail(err)
			skipped = append(skipped, why.With(lang.T("{name}未一起啟動：{why}", p.Name, err)))
		} else {
			list, also = append(list, got...), append(also, p.Name)
		}
	}
	return list, also, skipped
}

func (a *agent) answerStart(list []registry.Start) view.StartAnswer {
	out := view.StartAnswer{Started: []string{}, Also: []string{}, Skipped: []reply.Error{}}
	for _, s := range list {
		out.Started = append(out.Started, s.Server)
	}
	a.apply()
	out.State = a.state()
	return out
}

// plan 決定要啟動哪些。剛停掉的可能還記著在跑，說不行之前先重新看一次。
func (a *agent) plan(project, copy string, servers []string) ([]registry.Start, error) {
	list, err := a.registry.Plan(project, copy, servers)
	if err == nil || a.refresh() != nil {
		return list, err
	}
	return a.registry.Plan(project, copy, servers)
}

func (a *agent) start(r *http.Request) (any, error) {
	var b struct {
		chosen
		Use      bool // 開好之後切換過去
		Together bool // 指定了 server，也要開一起啟動的專案。沒有指定時一定會開
	}
	if err := reply.Read(r, &b); err != nil {
		return nil, err
	}
	b.who = who(r, b.By)
	a.power.Lock()
	defer a.power.Unlock()
	list, err := a.plan(b.Project, b.Copy, b.Servers)
	if err != nil && b.By != "" {
		err = a.advise(err)
	}
	if err != nil {
		return nil, refused(err)
	}
	var others []registry.Start
	var also []string
	var skipped []reply.Error
	if b.Together || len(b.Servers) == 0 {
		others, also, skipped = a.gather(a.registry.Together(b.Project))
		a.along(&b.chosen, a.registry.GroupOf(b.Project))
	}
	if up := a.launch(append(others, list...), b.chosen, false); b.Use && slices.Contains(up, b.Project) { // 沒開成功就不切換，原因會列在失敗裡
		if err := a.use(b.Project, b.Copy, b.who); err != nil {
			return nil, refused(err)
		}
	}
	answer := a.answerStart(list)
	answer.Also, answer.Skipped = append(answer.Also, also...), append(answer.Skipped, skipped...)
	return answer, nil
}

func (a *agent) restart(r *http.Request) (any, error) {
	var b chosen
	if err := reply.Read(r, &b); err != nil {
		return nil, err
	}
	b.who = who(r, b.By)
	a.restarts.Lock()
	defer a.restarts.Unlock()
	ids, servers := a.jobs(b)
	if len(ids) == 0 {
		return nil, reply.Because(http.StatusConflict, lang.T("沒有可重新啟動的伺服器，僅支援由 DevDomain 啟動的伺服器"))
	}
	a.stopJobs(b, ids...)
	if err := a.refresh(); err != nil { // 還記著舊的話，會以為已經在跑
		return nil, err
	}
	a.power.Lock()
	defer a.power.Unlock()
	_, again := a.jobs(b) // 剛停掉就有別人啟動了，不用再開一次
	left := slices.DeleteFunc(slices.Clone(servers), func(s string) bool { return slices.Contains(again, s) })
	if len(left) > 0 {
		list, err := a.registry.Plan(b.Project, b.Copy, left)
		if err != nil {
			return nil, refused(err)
		}
		if len(b.Servers) == 0 {
			b.group = a.registry.GroupOf(b.Project)
		}
		a.launch(list, b, true)
	}
	answer := a.answerStart(nil)
	answer.Started = servers
	return answer, nil
}

// stop 停掉某個專案的一份，或某一個 server。只停得了畫面上列出來的。
func (a *agent) stop(r *http.Request) error {
	var b struct {
		chosen
		PID  int
		Ours bool // 只停從 DevDomain 啟動的
		All  bool // 每個專案從 DevDomain 啟動的都停
	}
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	b.who = who(r, b.By)
	if b.All {
		var ids []string
		for _, j := range a.runner.Jobs() {
			ids = append(ids, j.ID)
		}
		a.stopNoted(b.chosen, ids...)
		return a.refresh()
	}
	pids := a.registry.PIDs(b.Project, b.Copy, b.Servers)
	ids, _ := a.jobs(b.chosen)
	if b.PID != 0 {
		if !a.registry.Knows(b.PID) {
			return reply.Because(http.StatusConflict, lang.T("找不到這個伺服器，可能已停止"))
		}
		pids, ids = []int{b.PID}, nil
	}
	var others []int
	commands := map[int]string{}
	a.mu.Lock()
	for _, pid := range pids {
		if e := a.known[pid]; e != nil && e.job != "" {
			ids = append(ids, e.job)
		} else if !b.Ours {
			others = append(others, pid)
			if e != nil {
				commands[pid] = shown(e.process)
			}
		}
	}
	a.mu.Unlock()
	a.stopNoted(b.chosen, ids...)
	for _, pid := range others {
		at, known := a.registry.Whose(pid)
		if err := scan.Kill(pid); err != nil {
			return reply.Because(http.StatusConflict, lang.T("無法停止，可能以其他身分執行：{why}", err))
		}
		if known {
			a.diary.project(b.who, events.Stopped, at.Project, lang.T("停止{server}", a.diary.call(at)))
			a.diary.told(at)
		} else {
			a.diary.project(b.who, events.Stopped, "", lang.T("停止{server}", commands[pid]))
		}
	}
	return a.refresh()
}

// stopNoted 停掉之後記一筆。重新啟動的不用，會記成重新啟動。
func (a *agent) stopNoted(c chosen, ids ...string) {
	jobs := slices.DeleteFunc(a.runner.Jobs(), func(j runner.Job) bool { return j.Failed || !slices.Contains(ids, j.ID) })
	a.memory.goneJobs(jobs)
	a.stopJobs(c, ids...)
	for _, j := range jobs {
		if j.Project == "" { // container 還沒開好就取消，沒有停掉什麼
			continue
		}
		a.diary.project(c.who, events.Stopped, j.Project, lang.T("停止{server}", a.diary.call(placeOf(j))))
	}
}

// use 切換到某一份。本來就是那一份的不用記。
func (a *agent) use(id, copy, by string) error {
	before := a.now(id)
	if err := a.registry.Use(id, copy); err != nil {
		return err
	}
	if g := a.now(id); g.Now != before.Now {
		a.diary.project(by, events.Switched, id, lang.T("{name}改用{copy}", g.Name, registry.CopyTitle(g.Now)))
	}
	a.memory.chose(id, registry.CopyName(copy))
	a.diary.seen(id)
	return nil
}

func (a *agent) now(id string) registry.Glance {
	list, _, _ := a.registry.Glance()
	if i := slices.IndexFunc(list, func(g registry.Glance) bool { return g.ID == id }); i >= 0 {
		return list[i]
	}
	return registry.Glance{}
}

const (
	logPart  = 256 << 10
	mostRuns = 500 // 選哪一次的清單最多列幾次，log 可以一直留著
)

func (a *agent) log(r *http.Request) (any, error) {
	q := r.URL.Query()
	folder, err := a.registry.Logs(q.Get("project"), q.Get("server"))
	if err != nil {
		return nil, refused(err)
	}
	folder = filepath.Join(a.o.Path("logs"), folder)
	active := map[string]bool{}
	for _, j := range a.runner.Jobs() {
		if !j.Failed && j.Log == folder {
			active[j.Run] = true
		}
	}
	out := control.Log{Runs: []control.LogRun{}, Run: q.Get("run")}
	for _, run := range runner.Runs(folder) {
		if out.Run == "" && (q.Get("copy") == "" || q.Get("copy") == run.Copy) {
			out.Run = run.ID
		}
		out.Runs = append(out.Runs, control.LogRun{Run: run, Title: registry.CopyTitle(run.Copy).String(), Active: active[run.ID]})
	}
	out.Gone = out.Run != "" && !slices.ContainsFunc(out.Runs, func(r control.LogRun) bool { return r.ID == out.Run })
	if len(out.Runs) > mostRuns {
		i := 0
		out.Runs = slices.DeleteFunc(out.Runs, func(r control.LogRun) bool { i++; return i > mostRuns && r.ID != out.Run })
	}
	if out.Run == "" || out.Gone {
		return out, nil
	}
	after, _ := strconv.ParseInt(q.Get("after"), 10, 64) // 沒寫或看不懂就從最後一段開始
	if out.Chunk, err = a.runner.Read(folder, out.Run, after, logPart); err != nil {
		return nil, refused(err)
	}
	return out, nil
}

// logAt 找某個時間點之前最後一次啟動，不管是哪個 server。
func (a *agent) logAt(r *http.Request) (any, error) {
	q := r.URL.Query()
	at, err := time.Parse(time.RFC3339, q.Get("at"))
	i := slices.IndexFunc(a.registry.State().Projects, func(p registry.ProjectState) bool { return p.ID == q.Get("project") })
	if err != nil || i < 0 {
		return control.LogAt{}, nil
	}
	var out control.LogAt
	var began time.Time
	for _, s := range a.registry.State().Projects[i].Servers {
		folder, err := a.registry.Logs(q.Get("project"), s.Path)
		if err != nil {
			return nil, refused(err)
		}
		for _, run := range runner.Runs(filepath.Join(a.o.Path("logs"), folder)) {
			if !run.Started.After(at) && run.Started.After(began) {
				out, began = control.LogAt{Server: s.Path, Run: run.ID}, run.Started
			}
		}
	}
	return out, nil
}

// meetAgain 重新認一次某個程式底下的 server。devdomain-host 重開過的話，會先看到 server，之後才知道是誰開的。
func (a *agent) meetAgain(root int) {
	a.round.Lock()
	defer a.round.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	for pid := range a.known {
		if _, under := scan.Under(pid, map[int]bool{root: true}); under {
			delete(a.known, pid)
		}
	}
	a.poke()
}

// attach 讓使用者自己在終端機開的程式接上專案。
func (a *agent) attach(r *http.Request) (any, error) {
	var b struct {
		PID, Port       int
		Folder, Project string
	}
	if err := reply.Read(r, &b); err != nil {
		return nil, err
	}
	at, alive := scan.Started(b.PID)
	if !alive {
		return nil, reply.Because(http.StatusConflict, lang.T("這個程式已結束"))
	}
	place, err := a.registry.Locate(b.Folder, strings.TrimSuffix(strings.ToLower(b.Project), ".localhost"))
	if err != nil {
		return nil, refused(err)
	}
	if b.Port == 0 {
		if b.Port, err = a.freePort(); err != nil {
			return nil, err
		}
	}
	a.mu.Lock()
	_, again := a.launched[b.PID]
	a.launched[b.PID] = launched{port: b.Port, started: at, place: place}
	a.mu.Unlock()
	if !again {
		a.meetAgain(b.PID)
	}
	usual, domain := a.registry.Describe(place)
	return control.Attached{Port: b.Port, Usual: usual, Domain: domain, Copy: registry.CopyTitle(place.Copy).String()}, nil
}
