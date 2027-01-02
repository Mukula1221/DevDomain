package host

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/events"
	"devdomain/internal/host/containers"
	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/runner"
	"devdomain/internal/host/view"
	"devdomain/internal/host/wsl"
	"devdomain/internal/reply"
	"devdomain/lang"
)

// stock 是 docker 和 podman 裡有哪些 container，停掉的也算。
type stock struct {
	mu     sync.Mutex       // 一次只問一輪
	at     atomic.Int64     // 上次問完的時間。docker 卡住時 mu 會被拿著很久，所以另外記
	failed map[string]error // 哪個指令問不到，和原因
	silent map[string]bool  // 不是沒有開，是沒有回應
	lists  map[string][]registry.Crate
}

// takeStock 問這幾個指令現在有哪些 container。
func (a *agent) takeStock(programs ...string) {
	s := &a.stock
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lists == nil {
		s.failed, s.silent, s.lists = map[string]error{}, map[string]bool{}, map[string][]registry.Crate{}
	}
	_, _, _, wait := a.registry.Watching()
	var wg sync.WaitGroup
	type answer struct {
		list   []containers.Status
		err    error
		silent bool
	}
	answers := make([]answer, len(programs))
	for i, program := range programs {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(a.ctx, wait)
			defer cancel()
			answers[i].list, answers[i].err = containers.All(ctx, program)
			answers[i].silent = answers[i].err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)
		})
	}
	began := time.Now()
	wg.Wait()
	for i, program := range programs {
		s.failed[program], s.silent[program] = answers[i].err, answers[i].silent
		if answers[i].silent { // 太忙的時候照樣留著上次看到的，不然會以為 container 都不見了
			s.failed[program] = lang.T("超過{time}沒有回應", config.AmountOf(wait))
			a.linuxes.heard(program, 0, answers[i].err, began)
			continue
		}
		s.lists[program] = nil
		live := 0
		for _, c := range answers[i].list {
			own := a.itself(c.Name)
			if own || a.allowed(c.Name) {
				if c.State != containers.Stopped && !own {
					live++
				}
				s.lists[program] = append(s.lists[program], registry.Crate{Own: own, Up: c.Up, ID: c.ID, Engine: c.Engine, Name: c.Name, Image: c.Image, State: c.State, Exit: c.Exit, Just: c.Just, Ports: c.Ports, Web: c.Web, File: c.File, Project: c.Project, Service: c.Service})
			}
		}
		a.linuxes.heard(program, live, answers[i].err, began)
	}
	all, known, seen := []registry.Crate{}, []string{}, map[string]bool{}
	for _, program := range a.engines() {
		err, asked := s.failed[program]
		if !asked || (err != nil && !s.silent[program]) {
			continue
		}
		if err == nil {
			known = append(known, program)
		}
		for _, c := range s.lists[program] {
			_, used := a.registry.Stored(registry.Need{Engine: c.Engine, Name: c.Name})
			if !seen[c.ID] || used { // docker 指令可能就是 podman，兩邊看到的一樣
				seen[c.ID] = true
				all = append(all, c)
			}
		}
	}
	var asleep []string
	for _, distro := range a.linuxes.asleep(a) {
		asleep = append(asleep, wsl.Engines(distro)...)
	}
	s.at.Store(time.Now().UnixNano())
	a.registry.SetCrates(all, known, asleep)
}

// lost 是問不到的指令。沒有開的只說用得到的，很多人裝了兩個但是只用一個。
func (a *agent) lost() []view.Lost {
	used := a.registry.Needed()
	for _, x := range a.registry.Stacks() {
		used = append(used, x.Engine)
	}
	s, out := &a.stock, []view.Lost{}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, program := range a.engines() {
		if err := s.failed[program]; err != nil && (s.silent[program] || (slices.Contains(used, program) && !errors.Is(err, containers.ErrMissing))) {
			out = append(out, view.NewLost(program, s.silent[program], err))
		}
	}
	return out
}

// allowed 是這個名稱的 container 要不要認。自己的不算，整體測試時只看說好的。
func (a *agent) allowed(name string) bool { return a.wants(containers.Container{Name: name}) }

// itself 是不是 DevDomain 自己的 container。會列出來，但是不能操作。
func (a *agent) itself(name string) bool {
	return name == a.o.Container && a.named(name)
}

var errItself = lang.T("DevDomain 本身，無法在此操作")

// watchStock 有群組用到 container 時定時看，畫面上的狀態才會是新的。
func (a *agent) watchStock() {
	for a.ctx.Err() == nil {
		_, every, _, _ := a.registry.Watching()
		needed, held := a.registry.Needed(), a.linuxes.holding()
		if len(needed)+len(held) > 0 {
			a.takeStock(slices.DeleteFunc(a.pause.awake(a.asks()), func(e string) bool {
				_, distro := wsl.Split(e)
				return distro != "" && !slices.Contains(needed, e) && !slices.Contains(held, distro)
			})...)
		}
		select {
		case <-a.ctx.Done():
		case <-a.restock:
		case <-time.After(every):
		}
	}
}

// fetch 在背景啟動輪到的 container，就緒之後從排隊清單拿掉，後面的才會繼續。
func (a *agent) fetch(id string, q *queued) {
	ctx, cancel := context.WithCancel(a.ctx)
	a.mu.Lock()
	q.busy, q.stop, q.done = true, cancel, make(chan struct{})
	a.mu.Unlock()
	go func() {
		defer close(q.done)
		defer cancel()
		got, err := a.provide(ctx, *q.need, q.who)
		if ctx.Err() != nil { // 被停掉了
			return
		}
		if err != nil {
			if got.noted {
				a.diary.first(id)
			}
			a.runner.GiveUp(id, 0, err)
		} else {
			if got.late {
				a.tellLate(id, *q.need)
			}
			a.runner.Done(id)
		}
		a.proceed()
	}()
}

// tellLate 只剩這一項還沒好的伺服器要先啟動了，在 log 寫下原因。
func (a *agent) tellLate(id string, n registry.Need) {
	jobs := a.runner.Jobs()
	waitsFor := a.waitsFor(jobs)
	_, said := a.registry.StartWait()
	for _, j := range jobs {
		if !j.Waiting || j.Project == "" {
			continue
		}
		if waits, _ := waitsFor(j, forever); len(waits) == 1 && waits[0].ID == id {
			a.runner.Note(j.ID, lang.T("{names}超過{time}仍未就緒，先啟動", a.registry.Call("", "", n.Ref()), config.Amount(said)))
		}
	}
}

// provided 是啟動一項 container 的結果。
type provided struct {
	noted bool // 失敗已經寫在事件裡了
	late  bool // 等太久還沒就緒
}

// provide 啟動一項 container，等到就緒。
func (a *agent) provide(ctx context.Context, n registry.Need, by string) (out provided, err error) {
	limit, _ := a.registry.StartWait()
	var began time.Time
	for {
		if err := a.reach(n.Engine); err != nil {
			return out, lang.T("無法使用 {engine}：{why}", n.Engine, err)
		}
		list := a.registry.CratesOf(n)
		stopped := func(c registry.Crate) bool { return c.State == containers.Stopped }
		crashed := slices.IndexFunc(list, func(c registry.Crate) bool { return stopped(c) && !c.Done() && c.Just })
		waiting := slices.ContainsFunc(list, func(c registry.Crate) bool {
			return c.State != containers.Running && !c.Done() && (!stopped(c) || n.Name != "") // compose 檔裡啟動之後還是停著的，是設定裡已經拿掉的
		})
		switch {
		case began.IsZero() && (len(list) == 0 || slices.ContainsFunc(list, stopped)):
			if out.noted, err = a.raise(ctx, n, by); err != nil {
				return out, err
			}
			a.linuxes.hold(n.Engine)
			began = time.Now()
			continue
		case crashed >= 0:
			why := lang.T("已自行結束，結束代碼{code}", list[crashed].Exit)
			if n.Name == "" { // 整個 compose 時要說是哪一個
				return provided{}, lang.T("container {name}啟動失敗：{why}", list[crashed].Name, why)
			}
			return provided{}, why
		case len(list) > 0 && !waiting:
			a.linuxes.hold(n.Engine)
			return out, nil
		case began.IsZero():
			began = time.Now()
		case time.Since(began) >= limit: // 不再等它，後面的先啟動
			return provided{late: true}, nil
		}
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case <-time.After(max(time.Second, a.registry.CheckEvery())):
		}
	}
}

// reach 問一個指令現在有哪些 container。關著的 WSL 會因此打開，裡面的 docker 還沒好的話多等一下。
func (a *agent) reach(engine string) error {
	_, distro := wsl.Split(engine)
	if distro != "" && !a.linuxes.has(distro) {
		return lang.T("找不到 WSL {name}", distro)
	}
	opening := distro != "" && !slices.Contains(a.linuxes.running(a), distro)
	_, _, _, wait := a.registry.Watching()
	for end := time.Now().Add(wait); ; {
		a.takeStock(engine)
		if err := a.stock.why(engine); err == nil || !opening || a.stock.missing(engine) || time.Now().After(end) {
			return err
		}
		select {
		case <-a.ctx.Done():
			return a.ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (s *stock) missing(program string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return errors.Is(s.failed[program], containers.ErrMissing)
}

func (s *stock) why(program string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.failed[program]
	if errors.Is(err, containers.ErrMissing) {
		return lang.T("找不到指令")
	}
	return err
}

// patient 是操作 container 最多等多久，跟建置的一樣。第一次啟動可能要下載 image。
func (a *agent) patient(ctx context.Context) (context.Context, context.CancelFunc) {
	limit, _ := a.registry.BuildWait()
	return context.WithTimeout(ctx, limit)
}

// late 把等太久被中斷的換成看得懂的原因。
func (a *agent) late(ctx context.Context, err error) error {
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		_, said := a.registry.BuildWait()
		return lang.T("超過{time}仍未完成", config.Amount(said))
	}
	return err
}

// raise 啟動一項 container。不見了的話，有 compose 檔就重新建立。noted 是失敗已經寫在事件裡了。
func (a *agent) raise(ctx context.Context, n registry.Need, by string) (noted bool, err error) {
	list := a.registry.CratesOf(n)
	if slices.ContainsFunc(list, func(c registry.Crate) bool { return c.Own }) { // 重新建立的話，正在用的 DevDomain 會被換掉
		return false, errItself
	}
	if s, ok := a.registry.StackOf(n); ok { // 建置有自己的時間限制
		w, err := a.work(s, creating, by)
		if err != nil {
			return false, err
		}
		select {
		case <-ctx.Done():
			w.stop()
		case <-w.done:
		}
		<-w.done
		_, err = w.now()
		return true, err
	}
	ctx, cancel := a.patient(ctx)
	defer cancel()
	switch {
	case n.Name != "" && len(list) > 0:
		err = containers.Do(ctx, n.Engine, "start", n.Name)
	case n.File != "":
		err = containers.Up(ctx, n.Engine, n.File, n.Project, n.Service)
	default:
		err = lang.T("找不到 container {name}", n.Name)
	}
	if err == nil {
		a.diary.note(by, events.Event{Kind: events.Started, Say: lang.T("啟動 container {name}", n.Title()), Crate: n.Key()})
	}
	return false, a.late(ctx, err)
}

// retry 啟動群組裡失敗或還在等的那一項，後面的會接著啟動。不在排隊的話回傳 false。
func (a *agent) retry(n registry.Need, by string) bool {
	stored, _ := a.registry.Stored(n)
	jobs := a.runner.Jobs()
	i := slices.IndexFunc(jobs, func(j runner.Job) bool { return j.Project == "" && j.Server == stored.Ref() })
	if i < 0 {
		return false
	}
	if jobs[i].Failed {
		a.launch(nil, chosen{who: by, needs: []registry.Need{stored}}, false)
	} else {
		a.runner.Free(jobs[i].ID)
		a.proceed()
	}
	return true
}

// recount 重新看群組裡的 container 現在怎樣。關著的 WSL 不會打開。
func (a *agent) recount(g registry.Group) {
	known := a.engines()
	var engines []string
	for _, x := range g.Containers {
		if slices.Contains(known, x.Engine) && !slices.Contains(engines, x.Engine) {
			engines = append(engines, x.Engine)
		}
	}
	if len(engines) > 0 {
		a.takeStock(engines...)
	}
}

// unfetch 取消群組裡還沒開好的 container，回傳排隊的編號。別的群組在等的留著。
func (a *agent) unfetch(g registry.Group) (ids []string) {
	for _, j := range a.runner.Jobs() {
		if j.Project != "" || j.Failed || j.Group != g.ID {
			continue
		}
		ids = append(ids, j.ID)
		a.mu.Lock()
		q := a.queue[j.ID]
		a.mu.Unlock()
		if q == nil || q.stop == nil {
			continue
		}
		q.stop()
		select { // 正在執行的指令停下來，之後才不會又開起來
		case <-q.done:
		case <-time.After(stopWork):
		}
	}
	return ids
}

// stopSupplies 停掉群組裡的 container。別的開著的群組也在用的留著，kept 說是哪一個群組。
func (a *agent) stopSupplies(g registry.Group, by string) (kept []view.Kept, err error) {
	if len(g.Containers) == 0 {
		return nil, nil
	}
	a.recount(g)
	for _, j := range a.runner.Jobs() { // 失敗的說明也收掉
		if j.Project == "" && j.Failed && a.registry.StepOf(g.ID, "", j.Server) > 0 {
			a.runner.Clear(j.ID)
		}
	}
	users := map[string]string{} // 還在用的 container → 哪一個群組
	for _, other := range a.registry.State().Groups {
		for _, x := range other.Containers {
			if other.Open && other.ID != g.ID && a.registry.Opened(other.ID) {
				for _, c := range a.registry.CratesOf(x.Need) {
					users[c.Engine+"/"+c.Name] = other.Name
				}
			}
		}
	}
	ctx, cancel := a.patient(a.ctx)
	defer cancel()
	var wg sync.WaitGroup
	failed := make([]error, len(g.Containers))
	for i, x := range g.Containers {
		user, names := "", []string{}
		for _, c := range a.registry.CratesOf(x.Need) {
			if c.State == containers.Stopped || c.Own {
				continue
			}
			if used := users[c.Engine+"/"+c.Name]; used != "" {
				user = used
			} else {
				names = append(names, c.Name)
			}
		}
		if user != "" {
			kept = append(kept, view.Kept{Project: x.Title(), Group: user})
		}
		if len(names) == 0 {
			continue
		}
		wg.Go(func() {
			if err := containers.Do(ctx, x.Engine, "stop", names...); err != nil {
				failed[i] = lang.T("無法停止 container {name}：{why}", x.Title(), err)
				return
			}
			a.boxes.hold(x.Engine, names) // 留在清單上，才能再啟動
			a.diary.note(by, events.Event{Kind: events.Stopped, Say: lang.T("停止 container {name}", x.Title()), Crate: x.Key()})
		})
	}
	wg.Wait()
	a.recount(g)
	a.lookAgain()
	return kept, errors.Join(failed...)
}

// lookAgain 馬上再看一次自動有網域的，畫面上的按鈕才不會跳回原本的樣子。
func (a *agent) lookAgain() {
	if on, _, _, wait := a.registry.Watching(); on {
		a.boxes.look(a.ctx, a.asks(), wait, a.wants)
		a.showBoxes()
	}
	signal(a.boxes.wake)
}

func (a *agent) serveContainers(answer func(pattern string, h func(r *http.Request) (any, error))) {
	show := func() view.Crates {
		all, engines := a.registry.Crates()
		crates := []view.Crate{}
		for _, c := range all {
			crates = append(crates, view.Crate{Crate: c, Finished: c.Done()})
		}
		return view.Crates{Containers: crates, Engines: append([]string{}, engines...), Asleep: append([]string{}, a.linuxes.asleep(a)...), Stacks: a.stackStates(), Lost: a.lost()}
	}
	answer("GET "+control.Path+"containers", func(r *http.Request) (any, error) {
		if distro := r.URL.Query().Get("wake"); distro != "" {
			if err := a.reach(wsl.Join("docker", distro)); err != nil && !a.stock.missing(wsl.Join("docker", distro)) {
				return nil, refused(lang.T("無法使用 {engine}：{why}", wsl.Join("docker", distro), err))
			}
			a.takeStock(a.engines()...)
		}
		_, every, _, _ := a.registry.Watching()
		if a.stock.age() >= every/2 { // 畫面開著時會一直問，不用每次都執行指令
			a.takeStock(a.pause.awake(a.engines())...)
		}
		return show(), nil
	})
	answer("GET "+control.Path+"containers/usage", func(r *http.Request) (any, error) { return map[string]any{"usages": a.usages(r.Context())}, nil })
	answer("PUT "+control.Path+"container/note", func(r *http.Request) (any, error) {
		var n registry.Note
		if err := reply.Read(r, &n); err != nil {
			return nil, err
		}
		return struct{}{}, a.registry.SaveNote(n.Need, n.Note)
	})
	answer("GET "+control.Path+"container/log", func(r *http.Request) (any, error) {
		c, err := a.crate(r.URL.Query().Get("engine"), r.URL.Query().Get("name"))
		if err != nil {
			return nil, err
		}
		if a.pause.on(c.Engine) {
			return nil, refused(containers.ErrUnreadable)
		}
		_, _, _, wait := a.registry.Watching()
		ctx, cancel := context.WithTimeout(r.Context(), wait)
		defer cancel()
		text, err := containers.Logs(ctx, c.Engine, c.Name, containerLines)
		if err == containers.ErrUnreadable {
			a.pause.begin()
		}
		if err != nil {
			return nil, refused(err)
		}
		return map[string]string{"text": text}, nil
	})
	answer("GET "+control.Path+"container/volumes", func(r *http.Request) (any, error) {
		q := r.URL.Query()
		list, err := a.targets(registry.Need{Engine: q.Get("engine"), Name: q.Get("name"), File: q.Get("file"), Project: q.Get("project")})
		if err != nil {
			return nil, err
		}
		ctx, cancel := a.patient(r.Context())
		defer cancel()
		volumes, err := containers.Volumes(ctx, q.Get("engine"), namesOf(list))
		if err != nil {
			return nil, refused(err)
		}
		return map[string]any{"volumes": volumes}, nil
	})
	answer("POST "+control.Path+"container/remove", func(r *http.Request) (any, error) {
		var b struct {
			registry.Need
			Volumes []string
		}
		if err := reply.Read(r, &b); err != nil {
			return nil, err
		}
		if err := a.remove(b.Need, b.Volumes, control.ByWho(r)); err != nil {
			return nil, err
		}
		return show(), nil
	})
	answer("POST "+control.Path+"container/terminal", func(r *http.Request) (any, error) {
		var n registry.Need
		if err := reply.Read(r, &n); err != nil {
			return nil, err
		}
		c, err := a.crate(n.Engine, n.Name)
		if err != nil {
			return nil, err
		}
		if c.State == containers.Stopped {
			return nil, refused(lang.T("container {name}未執行", c.Name))
		}
		if err := a.terminal(a.o.Path("terminals"), wsl.File(c.Name, c.Engine), containers.Shell(c.Engine, c.Name)); err != nil {
			return nil, refused(err)
		}
		return show(), nil
	})
	answer("POST "+control.Path+"container/folder", func(r *http.Request) (any, error) {
		var n registry.Need
		if err := reply.Read(r, &n); err != nil {
			return nil, err
		}
		list, err := a.targets(n)
		if err != nil {
			return nil, err
		}
		file, _, _ := strings.Cut(list[0].File, ",")
		if file == "" {
			return nil, refused(lang.T("找不到 container {name}", n.Title()))
		}
		_, distro := wsl.Split(n.Engine)
		if err := a.show(filepath.Dir(wsl.Local(distro, file))); err != nil {
			return nil, refused(err)
		}
		return show(), nil
	})
	answer("POST "+control.Path+"container/{action}", func(r *http.Request) (any, error) {
		var n registry.Need
		if err := reply.Read(r, &n); err != nil {
			return nil, err
		}
		if err := a.handle(r.PathValue("action"), n, control.ByWho(r)); err != nil {
			return nil, err
		}
		return show(), nil
	})
}

// usages 是正在執行的用了多少 CPU 和記憶體。問不到的那一邊不列，其他的照樣有。
func (a *agent) usages(ctx context.Context) []containers.Usage {
	_, engines := a.registry.Crates()
	engines = a.pause.awake(engines)
	_, _, _, wait := a.registry.Watching()
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	answers := make([][]containers.Usage, len(engines))
	var wg sync.WaitGroup
	for i, program := range engines {
		wg.Go(func() {
			list, err := containers.Usages(ctx, program)
			if err != nil && ctx.Err() == nil {
				logf("無法取得 container 的用量：{why}", err)
			}
			answers[i] = list
		})
	}
	wg.Wait()
	out := []containers.Usage{}
	for _, list := range answers {
		out = append(out, slices.DeleteFunc(list, func(u containers.Usage) bool { return !a.itself(u.Name) && !a.allowed(u.Name) })...)
	}
	return out
}

// behindWait 是網域打不開時，最多花多久看是哪個 container。
const behindWait = 3 * time.Second

// behind 說明這個 port 是哪個停著的 container 開的。網域打不開時才會問。
func (a *agent) behind(port int) *lang.Text {
	_, every, _, _ := a.registry.Watching()
	if a.stock.age() >= every {
		done := make(chan struct{})
		go func() {
			a.takeStock(a.pause.awake(a.asks())...)
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(behindWait): // docker 卡住時照樣顯示提示頁
		}
	}
	list, _ := a.registry.Crates()
	i := slices.IndexFunc(list, func(c registry.Crate) bool { return c.State == containers.Stopped && slices.Contains(c.Ports, port) })
	if i < 0 {
		return nil
	}
	return lang.T("container {name}未執行", list[i].Name)
}

// containerLines 是看 container 的 log 時最後幾行。
const containerLines = 500

// crate 找清單上的 container。只有列得出來的才能操作，名稱會變成指令的參數。
func (a *agent) crate(engine, name string) (registry.Crate, error) {
	if _, distro := wsl.Split(engine); !wsl.Valid(engine) || (distro == "" && !slices.Contains(a.engines(), engine)) || (distro != "" && !a.linuxes.has(distro)) {
		return registry.Crate{}, refused(lang.T("找不到 container {name}", name))
	}
	for range 2 {
		list, _ := a.registry.Crates()
		if i := slices.IndexFunc(list, func(c registry.Crate) bool { return c.Engine == engine && c.Name == name }); i >= 0 {
			return list[i], nil
		}
		a.reach(engine) // 可能是剛剛才建立的
	}
	if err := a.stock.why(engine); err != nil {
		return registry.Crate{}, refused(lang.T("無法使用 {engine}：{why}", engine, err))
	}
	return registry.Crate{}, refused(lang.T("找不到 container {name}", name))
}

func namesOf(list []registry.Crate) (names []string) {
	for _, c := range list {
		names = append(names, c.Name)
	}
	return names
}

// targets 是要操作哪幾個 container，n 沒有名稱時是整個 compose 檔。只有列得出來的才能操作，DevDomain 自己不行。
func (a *agent) targets(n registry.Need) (list []registry.Crate, err error) {
	switch {
	case n.Name != "":
		c, err := a.crate(n.Engine, n.Name)
		if err != nil {
			return nil, err
		}
		list = append(list, c)
	case n.File != "" && wsl.Valid(n.Engine):
		if err := a.reach(n.Engine); err != nil { // WSL 可能還關著
			return nil, refused(lang.T("無法使用 {engine}：{why}", n.Engine, err))
		}
		list = a.registry.CratesOf(n)
	}
	if len(list) == 0 {
		return nil, refused(lang.T("找不到 container {name}", n.Title()))
	}
	if slices.ContainsFunc(list, func(c registry.Crate) bool { return c.Own }) {
		return nil, refused(errItself)
	}
	return list, nil
}

// remove 刪除停掉的 container。volumes 是使用者勾選要一起刪的，別的 container 也在用的不行。
func (a *agent) remove(n registry.Need, volumes []string, by string) error {
	list, err := a.targets(n)
	if err != nil {
		return err
	}
	if i := slices.IndexFunc(list, func(c registry.Crate) bool { return c.State != containers.Stopped }); i >= 0 {
		return refused(lang.T("container {name}執行中，請先停止", list[i].Name))
	}
	ctx, cancel := a.patient(a.ctx)
	defer cancel()
	if len(volumes) > 0 { // 只能刪這幾個 container 自己的
		found, err := containers.Volumes(ctx, n.Engine, namesOf(list))
		if err != nil {
			return refused(err)
		}
		for _, name := range volumes {
			i := slices.IndexFunc(found, func(v containers.Volume) bool { return v.Name == name })
			if i < 0 || len(found[i].Users) > 0 {
				return refused(lang.T("無法刪除 volume {name}，可能有其他 container 正在使用", name))
			}
		}
	}
	err = containers.Remove(ctx, n.Engine, namesOf(list), volumes)
	if err == nil && n.Name == "" && list[0].Project != "" {
		if err := containers.DropNetworks(ctx, n.Engine, list[0].Project); err != nil {
			logf("無法刪除{name}的網路：{why}", list[0].Project, err) // container 已經刪掉了，留著網路不影響
		}
	}
	a.takeStock(n.Engine)
	a.showBoxes()
	if err != nil {
		return refused(err)
	}
	say := lang.T("刪除 container {name}", n.Title())
	if len(volumes) > 0 {
		say = lang.T("刪除 container {name}和 volume {volumes}", n.Title(), lang.Join(volumes))
	}
	a.diary.note(by, events.Event{Kind: events.Removed, Say: say})
	return nil
}

// handle 啟動、停止或重新啟動。n 沒有名稱時是整個 compose 檔。存在設定裡的用 compose 啟動，其他的要列得出來。
func (a *agent) handle(action string, n registry.Need, by string) error {
	if !slices.Contains(containers.Actions, action) {
		return reply.Because(http.StatusNotFound, lang.T("沒有「{what}」這個操作", action))
	}
	if action == "start" && a.retry(n, by) {
		return nil
	}
	stored, compose := a.registry.Stored(n)
	compose = compose && stored.File != ""
	list, err := a.targets(n)
	if err != nil && (!compose || action != "start" || len(a.registry.CratesOf(n)) > 0 || a.stock.why(n.Engine) != nil) { // 不見了但是有 compose 檔的，啟動時重新建立
		return err
	}
	if s, ok := a.registry.StackOf(n); ok && action == "start" { // 可能要建置很久，不等它
		if _, err := a.work(s, creating, by); err != nil {
			return refused(err)
		}
		return nil
	}
	names := namesOf(list)
	if len(list) > 0 && stored.Project == "" { // 使用者可能用別的專案名稱開過
		stored.Project = list[0].Project
	}
	ctx, cancel := a.patient(a.ctx)
	defer cancel()
	err = nil
	if action == "start" && compose && (n.Name == "" || len(names) == 0) {
		err = containers.Up(ctx, stored.Engine, stored.File, stored.Project, stored.Service)
	} else if len(names) > 0 {
		err = containers.Do(ctx, n.Engine, action, names...)
	}
	err = a.late(ctx, err)
	if action == "stop" {
		a.boxes.hold(n.Engine, names) // 留在清單上，才能再啟動
	} else if err == nil {
		a.linuxes.hold(n.Engine)
	}
	a.takeStock(n.Engine)
	a.lookAgain()
	if err != nil {
		return refused(err)
	}
	kind, text := events.Started, lang.T("啟動 container {name}", n.Title())
	switch action {
	case "stop":
		kind, text = events.Stopped, lang.T("停止 container {name}", n.Title())
	case "restart":
		kind, text = events.Restarted, lang.T("重新啟動 container {name}", n.Title())
	}
	a.diary.note(by, events.Event{Kind: kind, Say: text, Crate: n.Key()})
	return nil
}

func (s *stock) age() time.Duration { return time.Since(time.Unix(0, s.at.Load())) }
