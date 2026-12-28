package host

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"devdomain/internal/host/control"
	"devdomain/internal/host/project"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/runner"
	"devdomain/internal/host/scan"
	"devdomain/internal/host/sdk"
	"devdomain/internal/host/view"
	"devdomain/internal/reply"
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
	active := map[string]bool{}
	for i, j := range jobs {
		out[i] = registry.Job{ID: j.ID, Project: j.Project, Copy: j.Copy, Server: j.Server, Stopping: j.Stopping, Failed: j.Failed, Ready: j.Ready, Logged: j.Run != "", Code: j.Code, Lines: j.Lines}
		active[j.ID] = !j.Failed
	}
	a.registry.SetJobs(out)
	a.mu.Lock()
	for pid, l := range a.launched {
		if l.job != "" && !active[l.job] {
			delete(a.launched, pid)
		}
	}
	a.mu.Unlock()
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
			return 0, fmt.Errorf("找不到空的 port：%w", err)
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
	return 0, errors.New("找不到空的 port")
}

func (a *agent) freePort() (int, error) {
	given := map[int]bool{} // 剛給出去、還沒開起來的
	for _, j := range a.runner.Jobs() {
		given[j.Port] = true
	}
	return findPort(func(port int) bool { return given[port] || a.registry.Usual(port) })
}

// ready 是啟動之前先查好的事。problem 是不能啟動的原因。
type ready struct {
	sdk.Ready
	problem string
}

func (a *agent) prepare(s registry.Start) (out ready) {
	if out.problem = project.NotInstalled(s.Folder, s.Root, s.Command); out.problem != "" {
		return out
	}
	base, err := runner.Environment()
	if err == nil {
		out.Ready, err = sdk.Prepare(a.ctx, base, sdk.Launch{Folder: s.Folder, Root: s.Root, Command: s.Command, Env: s.Env})
	}
	if err != nil {
		out.problem = err.Error()
	}
	return out
}

// launch 啟動這幾個 server。開不起來的會列在失敗裡，回傳有沒有任何一個開起來。
func (a *agent) launch(list []registry.Start, by string) (any bool) {
	picked := make([]ready, len(list))
	for i, s := range list { // 要執行好幾個工具來問版本，不能佔著鎖
		picked[i] = a.prepare(s)
	}
	a.round.Lock() // 還沒記下是誰開的之前，不能去檢查
	defer a.round.Unlock()
	wait, runs, size := a.registry.Limits()
	note := ""
	if by != "" {
		note = "（" + registry.Before(by) + "啟動的）"
	}
	for i, s := range list {
		spec := runner.Spec{Project: s.Project, Copy: s.Copy, Server: s.Server, Folder: s.Folder, Log: filepath.Join(a.o.Path("logs"), s.Log), Note: note}
		if using := picked[i].Using; using != "" {
			spec.Note = "（用 " + using + "）" + note
		}
		if message := picked[i].problem; message != "" {
			a.runner.Fail(spec, message)
			continue
		}
		port, err := a.freePort()
		if err != nil {
			a.runner.Fail(spec, err.Error())
			continue
		}
		line := project.Prepare(s.Folder, s.Command, port, s.Usual)
		spec.Command, spec.Env, spec.Port = line.Command, append(line.Env, picked[i].Env...), port
		job, err := a.runner.Start(spec, runner.Limits{Wait: wait, Runs: runs, Size: size})
		if err != nil {
			a.runner.Fail(spec, err.Error())
			continue
		}
		at, _ := scan.Started(job.PID)
		a.mu.Lock()
		a.launched[job.PID] = launched{job.ID, port, at, s.Place}
		a.mu.Unlock()
		any = true
	}
	a.syncJobs()
	return any
}

// chosen 是使用者要操作哪一份的哪幾個 server。沒寫 server 就是全部。
type chosen struct {
	Project, Copy string
	Servers       []string
	By            string // 替使用者操作的 AI 工具。使用者自己操作時是空白
}

func (a *agent) stopJobs(c chosen, ids ...string) {
	if c.By == "" {
		a.runner.Stop(ids...)
	} else {
		a.runner.StopWith(registry.Before(c.By)+"停掉了", ids...)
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

// together 找出要一起啟動的其他專案。已經在跑的，或是開關關掉的，不用理。
func (a *agent) together(id string) (list []registry.Start, also []string, skipped []reply.Error) {
	projects := a.registry.State().Projects
	for _, other := range a.registry.Together(id) {
		i := slices.IndexFunc(projects, func(p registry.ProjectState) bool { return p.ID == other })
		if i < 0 || len(projects[i].Missing) == 0 {
			continue
		}
		p := projects[i]
		if got, err := a.registry.Plan(p.ID, p.Now, nil); err != nil {
			_, why, _ := reply.Fail(err)
			why.Message = p.Name + " 沒有一起啟動：" + why.Message
			skipped = append(skipped, why)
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

func (a *agent) start(r *http.Request) (any, error) {
	var b struct {
		chosen
		Use      bool // 開好之後切換過去
		Together bool // 指定了 server，也要開一起啟動的專案。沒有指定時一定會開
	}
	if err := reply.Read(r, &b); err != nil {
		return nil, err
	}
	a.power.Lock()
	defer a.power.Unlock()
	list, err := a.registry.Plan(b.Project, b.Copy, b.Servers)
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
		others, also, skipped = a.together(b.Project)
	}
	a.launch(others, b.By)
	if a.launch(list, b.By) && b.Use { // 沒開成功就不切換，原因會列在失敗裡
		if err := a.registry.Use(b.Project, b.Copy); err != nil {
			return nil, refused(err)
		}
	}
	answer := a.answerStart(list)
	answer.Also, answer.Skipped = append(answer.Also, also...), append(answer.Skipped, skipped...)
	return answer, nil
}

// advise 補上 AI 可以照著打的指令。不能請 AI「照平常的方式開」：AI 工具常用系統管理員身分在跑，
// 一般身分的 devdomain-host 看不到那種程式在哪個資料夾，開了也認不出是哪個專案。
func (a *agent) advise(err error) error {
	var unlisted registry.Unlisted
	var fixable *reply.Error
	run := a.o.Command() + " run "
	how := "在 server 的資料夾執行 " + run + "加上平常的啟動指令，例如 " + run + "npm run dev。"
	switch {
	case errors.As(err, &unlisted):
		return errors.New(err.Error() + "。" + how + "開過一次就會記住，之後可以用 start_server。")
	case errors.As(err, &fixable) && fixable.Code == registry.NoCommand:
		return errors.New("DevDomain " + err.Error() + "。" + how + "使用者在 DevDomain 到這個專案的「設定」填好啟動指令之後，就能用 start_server。")
	case errors.As(err, &fixable) && fixable.Code == registry.NothingToStart:
		return errors.New(err.Error() + "。用 server 指定要啟動哪一個。")
	}
	return err
}

func (a *agent) restart(r *http.Request) (any, error) {
	var b chosen
	if err := reply.Read(r, &b); err != nil {
		return nil, err
	}
	a.restarts.Lock()
	defer a.restarts.Unlock()
	ids, servers := a.jobs(b)
	if len(ids) == 0 {
		return nil, reply.Because(http.StatusConflict, "沒有從 DevDomain 啟動的 server 可以重新啟動")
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
		a.launch(list, b.By)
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
	if b.All {
		var ids []string
		for _, j := range a.runner.Jobs() {
			ids = append(ids, j.ID)
		}
		a.stopJobs(b.chosen, ids...)
		return a.refresh()
	}
	pids := a.registry.PIDs(b.Project, b.Copy, b.Servers)
	ids, _ := a.jobs(b.chosen)
	if b.PID != 0 {
		if !a.registry.Knows(b.PID) {
			return reply.Because(http.StatusConflict, "找不到這個 server，可能已經停了")
		}
		pids, ids = []int{b.PID}, nil
	}
	var others []int
	a.mu.Lock()
	for _, pid := range pids {
		if e := a.known[pid]; e != nil && e.job != "" {
			ids = append(ids, e.job)
		} else if !b.Ours {
			others = append(others, pid)
		}
	}
	a.mu.Unlock()
	a.stopJobs(b.chosen, ids...)
	for _, pid := range others {
		if err := scan.Kill(pid); err != nil {
			return reply.Because(http.StatusConflict, fmt.Sprintf("停不掉，可能是用別的身分開的：%v", err))
		}
	}
	return a.refresh()
}

const logPart = 256 << 10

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
		out.Runs = append(out.Runs, control.LogRun{Run: run, Title: registry.CopyTitle(run.Copy), Active: active[run.ID]})
	}
	if out.Run == "" {
		return out, nil
	}
	after, _ := strconv.ParseInt(q.Get("after"), 10, 64) // 沒寫或看不懂就從最後一段開始
	if out.Chunk, err = a.runner.Read(folder, out.Run, after, logPart); err != nil {
		return nil, refused(err)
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
		return nil, reply.Because(http.StatusConflict, "這個程式已經結束了")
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
	return control.Attached{Port: b.Port, Usual: usual, Domain: domain, Copy: registry.CopyTitle(place.Copy)}, nil
}
