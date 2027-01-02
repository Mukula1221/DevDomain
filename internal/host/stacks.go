package host

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/events"
	"devdomain/internal/host/containers"
	"devdomain/internal/host/control"
	"devdomain/internal/host/project"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/runner"
	"devdomain/internal/host/stacks"
	"devdomain/internal/host/view"
	"devdomain/internal/host/wsl"
	"devdomain/internal/reply"
	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

// 對一個從檔案建立的 container 可以做的事。
const (
	creating = "create" // 建立並啟動。image 不在的話，會先建置或下載
	applying = "apply"  // 照改過的檔案重新建立
	building = "build"  // 重新建置，再換上新的
	pulling  = "pull"   // 下載新版的 image，再換上新的
)

// renewing 是新版下載或建置好了，正在換上去。只用來告訴畫面，不是可以做的事。
const renewing = "renew"

// stopWork 是按「停止」之後，最多等 docker 收尾多久。
const stopWork = 10 * time.Second

// work 是正在建置或下載的一件事，做完之後留著失敗的原因。
type work struct {
	what string
	stop context.CancelFunc
	done chan struct{}

	mu    sync.Mutex
	line  string // 最新的一行
	pulls []containers.Pull
	swaps bool // 正在換 container，停在一半會少掉 container，所以不能取消
	err   error
}

// cancel 是使用者按「取消」。已經來不及的話回傳 false。
func (w *work) cancel() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.swaps {
		return false
	}
	w.stop()
	return true
}

func (w *work) swap() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.swaps = true
}

type works struct {
	mu  sync.Mutex
	all map[string]*work // 用 stack 的編號找，只留最後一次
}

func (w *works) of(id string) *work {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.all[id]
}

func (w *work) running() bool {
	select {
	case <-w.done:
		return false
	default:
		return true
	}
}

func (w *work) now() (line string, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.line, w.err
}

// stage 是做到哪裡：每個 image 下載了多少，和是不是已經在換 container。
func (w *work) stage() (pulls []containers.Pull, swaps bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]containers.Pull{}, w.pulls...), w.swaps
}

// scribe 把印出來的寫進檔案，順便記住最新的一行。
type scribe struct {
	*work
	file  io.Writer
	rest  []byte
	pulls *containers.Pulls // 沒有要看下載進度是 nil
	old   bool              // compose 不支援進度
}

func (s *scribe) Write(p []byte) (int, error) {
	s.rest = append(s.rest, p...)
	for {
		i := bytes.IndexAny(s.rest, "\r\n")
		if i < 0 {
			return len(p), nil
		}
		line := containers.Clean(string(s.rest[:i]))
		s.rest = s.rest[i+1:]
		if line == "" {
			continue
		}
		if s.pulls != nil {
			if say, ok := s.pulls.Read(line); ok {
				s.mu.Lock()
				s.work.pulls = s.pulls.List()
				s.mu.Unlock()
				if line = say; line == "" {
					continue
				}
			}
			s.old = s.old || containers.Unwatchable(line)
		}
		s.mu.Lock()
		s.line = line
		s.mu.Unlock()
		if _, err := io.WriteString(s.file, line+"\n"); err != nil {
			return 0, err
		}
	}
}

var (
	errStoppedByUser = lang.T("已停止")
	errSwapping      = lang.T("正在重新建立 container，無法取消")
)

// work 開始做一件事，不會等到做完。同一項正在做的話，就用那一次的。
func (a *agent) work(s registry.Stack, what, by string) (*work, error) {
	a.works.mu.Lock()
	defer a.works.mu.Unlock()
	if old := a.works.all[s.ID]; old != nil && old.running() {
		return old, nil
	}
	steps, err := a.stepsOf(s, what)
	if err != nil {
		return nil, err
	}
	limit, said := a.registry.BuildWait()
	ctx, cancel := context.WithTimeout(a.ctx, limit)
	w := &work{what: what, stop: cancel, done: make(chan struct{})}
	a.works.all[s.ID] = w
	go func() {
		defer cancel()
		defer close(w.done)
		err := a.carry(ctx, s, w, steps)
		_, swaps := w.stage()
		kept := errors.Is(err, context.Canceled) && what == pulling && !swaps // 原本的 container 都沒有動到
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			err = lang.T("超過{time}仍未完成", config.Amount(said))
		case kept:
			err = nil
		case errors.Is(err, context.Canceled):
			err = errStoppedByUser
		}
		a.takeStock(s.Engine)
		signal(a.boxes.wake)
		w.mu.Lock()
		w.err = err
		w.mu.Unlock()
		if a.ctx.Err() != nil { // DevDomain 自己要關了
			return
		}
		crate := a.registry.NeedOf(s).Key()
		if err != nil {
			say := lang.T("container {name}啟動失敗：{why}", s.Name, err)
			if what == pulling && !swaps {
				say = lang.T("下載 {name} 的 image 失敗：{why}", s.Name, err)
			}
			a.diary.note(by, events.Event{Kind: events.Failed, Bad: true, Crate: crate, Say: say})
			return
		}
		if kept {
			a.diary.note(by, events.Event{Kind: events.Stopped, Crate: crate, Say: lang.T("取消下載 {name} 的 image", s.Name)})
			return
		}
		a.linuxes.hold(s.Engine)
		if what == pulling {
			a.diary.note(by, events.Event{Kind: events.Changed, Crate: crate, Say: lang.T("更新 {name} 的 image", s.Name)})
			return
		}
		a.diary.note(by, events.Event{Kind: events.Started, Crate: crate, Say: lang.T("啟動 container {name}", s.Name)})
	}()
	return w, nil
}

// carry 一步一步做完，記下是用哪一版的檔案做的。
func (a *agent) carry(ctx context.Context, s registry.Stack, w *work, steps []step) error {
	if err := os.MkdirAll(filepath.Dir(a.registry.StackPath(s.ID, "")), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(a.registry.StackPath(s.ID, ".log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	mark := a.markOf(s) // 建置途中又改的，之後還要再套用一次
	env := environOf(s)
	run := func(line []string, watch bool) (err error, old bool) {
		out, env := &scribe{work: w, file: file}, env
		w.mu.Lock()
		w.pulls, w.line = nil, "" // 上一步的
		w.mu.Unlock()
		if watch {
			out.pulls, env = &containers.Pulls{}, containers.Watched(s.Engine, env)
		}
		err = runner.Through(ctx, stopWork, out, env, line[0], line[1:]...)
		out.Write([]byte("\n")) // 最後一行可能沒有換行
		return err, out.old
	}
	for _, step := range steps {
		if step.swaps {
			w.swap()
			if ctx.Err() != nil { // 剛好在這之前取消
				return ctx.Err()
			}
		}
		err, old := run(step.line, step.pulls)
		if err != nil && old && ctx.Err() == nil {
			err, _ = run(step.line, false)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if line, _ := w.now(); line != "" {
				return containers.Said(line)
			}
			return err
		}
	}
	return a.registry.Apply(s.ID, mark)
}

// environOf 是執行 compose 時的環境變數。
func environOf(s registry.Stack) []string {
	env := append(os.Environ(), "WSL_UTF8=1")
	if _, distro := wsl.Split(s.Engine); distro == "" && !s.Dockerfile {
		for name, value := range s.Values { // compose 會先用電腦的環境變數，同名的話填了也沒有用
			env = append(env, name+"="+value)
		}
	}
	return env
}

// step 是要執行的一個指令。
type step struct {
	line  []string
	pulls bool // 可能會下載 image，要看進度。需要建置的不看，不然讀不到建置的過程
	swaps bool // 會換掉正在用的 container
}

// stepsOf 是要執行哪幾個指令。Dockerfile 的先寫好 compose 檔。
func (a *agent) stepsOf(s registry.Stack, what string) ([]step, error) {
	values, err := a.writeStack(s)
	if err != nil {
		return nil, err
	}
	run := func(args ...string) []string {
		program, all := containers.Lines(s.Engine, a.registry.ComposeOf(s), s.Name, values, append(args, s.Services...)...)
		return append([]string{program}, all...)
	}
	up := step{line: run("up", "-d"), pulls: !s.Builds}
	swap := step{line: up.line, swaps: true}
	switch what {
	case creating:
		return []step{up}, nil
	case applying:
		return []step{{line: run("up", "-d", "--build"), pulls: !s.Builds}}, nil
	case building:
		return []step{{line: run("build")}, swap}, nil
	case pulling:
		var out []step
		if !s.Dockerfile {
			out = append(out, step{line: run("pull", "--ignore-buildable"), pulls: true})
		}
		if s.Builds {
			out = append(out, step{line: run("build", "--pull")})
		}
		return append(out, swap), nil
	}
	return nil, reply.Because(http.StatusNotFound, lang.T("沒有「{what}」這個操作", what))
}

// buildOf 是 Dockerfile 要怎麼寫成 compose 檔。
func (a *agent) buildOf(s registry.Stack) stacks.Build {
	b := stacks.Build{Name: s.Name, File: s.File, Context: s.Context, Target: s.Target, Args: s.Values, Ports: s.Ports, Env: s.Env, Keep: s.Keep, At: func(path string) string {
		if _, distro := wsl.Split(s.Engine); distro != "" {
			return wsl.Path(path)
		}
		return path
	}}
	if s.EnvFile {
		b.EnvFile = filepath.Join(filepath.Dir(s.File), ".env")
	}
	return b
}

// writeStack 寫好這一項要用的檔案。values 是填的變數放在哪裡，沒有是空白。
func (a *agent) writeStack(s registry.Stack) (values string, err error) {
	if err := os.MkdirAll(filepath.Dir(a.registry.StackPath(s.ID, "")), 0o700); err != nil {
		return "", err
	}
	if s.Dockerfile {
		text, wrong := a.buildOf(s).Compose()
		if len(wrong) > 0 {
			return "", wrong[0].Why
		}
		return "", filesys.WriteFile(a.registry.ComposeOf(s), text, 0o600)
	}
	if len(s.Values) == 0 {
		return "", nil
	}
	values = a.registry.StackPath(s.ID, ".env")
	return values, filesys.WriteFile(values, stacks.Values(s.Values), 0o600)
}

// reachable 是不用打開 WSL 就讀得到檔案。
func (a *agent) reachable(engine string) bool {
	_, distro := wsl.Split(engine)
	return distro == "" || slices.Contains(a.linuxes.running(a), distro)
}

// markOf 是用到的檔案現在的內容，只用來看有沒有改過。讀不到是空白。
func (a *agent) markOf(s registry.Stack) string {
	_, distro := wsl.Split(s.Engine)
	files := append([]string{s.File}, s.Watch...)
	if s.EnvFile || !s.Dockerfile {
		files = append(files, filepath.Join(filepath.Dir(wsl.Local(distro, s.File)), ".env"))
	}
	if !s.Dockerfile {
		files = append(files, containers.Files(s.Engine, s.File)[1:]...)
	}
	s.Applied, s.Watch = "", nil // 其他的設定改了也要套用
	sum := sha256.New()
	json.NewEncoder(sum).Encode(s)
	for i, file := range files {
		b, err := os.ReadFile(wsl.Local(distro, file))
		if err != nil && i == 0 {
			return ""
		}
		sum.Write(b) // 沒有 .env 是常有的事，跟空的一樣
		sum.Write([]byte{0})
	}
	return hex.EncodeToString(sum.Sum(nil))
}

func (a *agent) stackState(s registry.Stack) view.StackState {
	x := view.StackState{ID: s.ID, Name: s.Name, Engine: s.Engine, File: a.registry.ComposeOf(s), Source: s.File, Dockerfile: s.Dockerfile, Builds: s.Builds, Pulls: []containers.Pull{}}
	if w := a.works.of(s.ID); w != nil {
		line, err := w.now()
		if w.running() {
			pulls, swaps := w.stage()
			x.Doing, x.Line, x.Pulls = w.what, line, pulls
			if swaps {
				x.Doing = renewing
			}
		} else if err != nil {
			_, swaps := w.stage()
			x = x.Because(err)
			x.Unloaded = w.what == pulling && !swaps
		}
	}
	return x
}

// stackStates 是每一項現在怎樣，檔案有沒有改過。
func (a *agent) stackStates() []view.StackState {
	out := []view.StackState{}
	for _, s := range a.registry.Stacks() {
		x := a.stackState(s)
		if a.reachable(s.Engine) {
			mark := a.markOf(s)
			x.Gone, x.Changed = mark == "", mark != "" && s.Applied != "" && mark != s.Applied
		}
		out = append(out, x)
	}
	return out
}

// stackNews 是正在處理的，和啟動失敗、還沒處理的。畫面每秒都會問，所以不看檔案有沒有改過。
func (a *agent) stackNews() []view.StackState {
	out := []view.StackState{}
	for _, s := range a.registry.Stacks() {
		if x := a.stackState(s); x.Wrong != "" || x.Doing != "" {
			out = append(out, x)
		}
	}
	return out
}

var valueName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// folderOf 是 Dockerfile 建置的資料夾沒有填時用的。
func folderOf(file string) string { return file[:strings.LastIndexAny(file, `/\`)] }

// planReader 讀 compose 檔裡有什麼。
type planReader func(ctx context.Context, engine, file string) (containers.Plan, error)

// plans 記住讀過的 compose 檔。讀一次要執行 compose，將近一秒，填表單時一直檢查不能每次都讀。
type plans struct {
	mu  sync.Mutex
	all map[string]containers.Plan
}

// onlyLocal 確認讀 compose 檔時不會連到別台電腦。只有 Windows 會把 //名稱 當成別台電腦，WSL 裡的不會。
func onlyLocal(engine, file string) error {
	if _, distro := wsl.Split(engine); distro != "" || runtime.GOOS != "windows" {
		return nil
	}
	return stacks.OnlyLocal(containers.Files(engine, file))
}

func (p *plans) fresh(ctx context.Context, engine, file string) (plan containers.Plan, err error) {
	if err = onlyLocal(engine, file); err == nil {
		plan, err = containers.Read(ctx, engine, file)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil {
		delete(p.all, engine+"\n"+file)
		return plan, err
	}
	if p.all == nil {
		p.all = map[string]containers.Plan{}
	}
	p.all[engine+"\n"+file] = plan
	return plan, nil
}

// known 用上次讀到的，沒有讀過才去讀。
func (p *plans) known(ctx context.Context, engine, file string) (containers.Plan, error) {
	p.mu.Lock()
	plan, ok := p.all[engine+"\n"+file]
	p.mu.Unlock()
	if ok {
		return plan, nil
	}
	return p.fresh(ctx, engine, file)
}

// checkStack 檢查使用者填的，補上從檔案看出來的。
func (a *agent) checkStack(ctx context.Context, s *registry.Stack, read planReader) error {
	var ps config.Problems
	wrong := func(field string, why error) {
		text, ok := why.(*lang.Text)
		if !ok {
			text = lang.T("{what}", why.Error())
		}
		ps = append(ps, config.NewProblem(s.ID, field, text))
	}
	if engine := s.Engine; !wsl.Valid(engine) || !a.offers(engine) {
		wrong("engine", lang.T("無法使用 {engine}：{why}", engine, lang.T("找不到指令")))
		return ps
	}
	_, distro := wsl.Split(s.Engine)
	name := s.File[strings.LastIndexAny(s.File, `/\`)+1:]
	info, err := os.Stat(wsl.Local(distro, s.File))
	absolute := filepath.IsAbs(s.File) || (distro != "" && strings.HasPrefix(s.File, "/"))
	if err != nil || info.IsDir() || !absolute || (s.Dockerfile && !stacks.IsDockerfile(name)) || (!s.Dockerfile && !stacks.IsCompose(name)) {
		wrong("file", lang.T("找不到{file}", s.File))
		return ps
	}
	s.Builds, s.Watch = s.Dockerfile, nil
	if s.Dockerfile {
		s.Services = nil
		if strings.TrimSpace(s.Context) == "" {
			s.Context = folderOf(s.File)
		}
		if info, err := os.Stat(wsl.Local(distro, s.Context)); err != nil || !info.IsDir() {
			wrong("context", lang.T("找不到{file}", s.Context))
		}
		if _, problems := a.buildOf(*s).Compose(); len(problems) > 0 {
			for _, p := range problems {
				wrong(p.Field, p.Why)
			}
		}
	} else {
		s.Context, s.Target, s.Ports, s.Env, s.EnvFile, s.Keep = "", "", "", "", false, ""
		plan, err := read(ctx, s.Engine, s.File)
		if err != nil {
			wrong("file", err)
			return ps
		}
		for _, service := range plan.Services {
			if service.Builds {
				s.Builds = true
			}
			if service.Build != "" && !stacks.Far(service.Build, s.File) { // 還沒啟動，不能連到別台電腦
				s.Watch = append(s.Watch, service.Build)
			}
		}
		for _, name := range s.Services {
			if !slices.ContainsFunc(plan.Services, func(x containers.Service) bool { return x.Name == name }) {
				wrong("services", lang.T("compose 檔裡沒有{name}", name))
			}
		}
		for _, v := range a.args(s.Engine, s.File, plan.Variables) {
			if v.Required && !v.Set && s.Values[v.Name] == "" {
				wrong("values."+v.Name, lang.T("請填寫"))
			}
		}
	}
	for name, value := range s.Values {
		if !valueName.MatchString(name) {
			wrong("values."+name, lang.T("名稱格式錯誤"))
		} else if value == "" { // 沒有填的用檔案裡的預設值
			delete(s.Values, name)
		} else if strings.ContainsAny(value, "\r\n") {
			wrong("values."+name, lang.T("只能有一行"))
		}
	}
	if len(ps) > 0 {
		return ps
	}
	return nil
}

// opensOf 是還沒新增的這一項，啟動之後要用哪些 port。
func (a *agent) opensOf(ctx context.Context, s registry.Stack) (out []containers.Open, err error) {
	if s.Dockerfile {
		fixed, err := stacks.Fixed(s.Ports)
		for _, port := range fixed {
			out = append(out, containers.Open{Port: port, Protocol: config.TCP})
		}
		return out, err
	}
	s.ID = "new-" + rand.Text()[:8]
	values, err := a.writeStack(s)
	if err != nil {
		return nil, err
	}
	out, err = containers.Opens(ctx, s.Engine, s.File, s.Name, values, environOf(s), s.Services...)
	if values != "" {
		if left := os.Remove(values); err == nil {
			err = left
		}
	}
	return out, err
}

// checkPorts 看要用的 port 是不是已經被佔用。不看的話，沒有衝突的服務會先啟動，留下一半。
func (a *agent) checkPorts(ctx context.Context, s registry.Stack) error {
	_, distro := wsl.Split(s.Engine)
	far := func(engine string) bool { _, other := wsl.Split(engine); return other != distro }
	var wg sync.WaitGroup
	wg.Go(func() { a.takeStock(slices.DeleteFunc(a.engines(), far)...) }) // 清單可能是幾秒前的
	opens, err := a.opensOf(ctx, s)
	wg.Wait()
	if err != nil {
		return config.Problems{config.NewProblem(s.ID, "file", lang.Wrap(err))}
	}
	if len(opens) == 0 {
		return nil
	}
	crates, _ := a.registry.Crates()
	crates = slices.DeleteFunc(crates, func(c registry.Crate) bool { return far(c.Engine) || c.State == containers.Stopped })
	own := func(c registry.Crate) bool { return c.Project == s.Name }
	var busy []*lang.Text
	for _, o := range opens {
		var by *lang.Text
		i := slices.IndexFunc(crates, func(c registry.Crate) bool { return o.Protocol == config.TCP && slices.Contains(c.Ports, o.Port) })
		switch {
		case i >= 0 && !own(crates[i]):
			by = lang.T("container（{name}）", crates[i].Name)
		case i >= 0: // 自己已經開著，再啟動也不會衝突
		case distro != "": // 看不到 WSL 裡的程式用了哪些
		case o.Protocol == config.UDP && slices.ContainsFunc(crates, own): // docker 沒有列出 UDP 的，分不出是不是自己
		default:
			by = a.holder(o.Protocol, o.Port)
		}
		if by != nil {
			busy = append(busy, lang.T("{port}被{by}佔用", "localhost:"+strconv.Itoa(o.Port), by))
		}
	}
	if len(busy) == 0 {
		return nil
	}
	field := "services"
	if s.Dockerfile {
		field = "ports"
	}
	return config.Problems{config.NewProblem(s.ID, field, lang.T("{what}", lang.Join(busy)))}
}

// args 是 compose 檔裡要填的變數。.env 或電腦的環境變數已經有值的要說，但是不說是什麼值。
func (a *agent) args(engine, file string, all []containers.Variable) []stacks.Arg {
	_, distro := wsl.Split(engine)
	known := stacks.NamesIn(filepath.Join(filepath.Dir(wsl.Local(distro, file)), ".env"))
	out := []stacks.Arg{}
	for _, v := range all {
		_, set := os.LookupEnv(v.Name)
		out = append(out, stacks.Arg{Name: v.Name, Default: v.Default, Required: v.Required, Set: (set && distro == "") || slices.Contains(known, v.Name)})
	}
	return out
}

// offers 是這個指令能不能用。
func (a *agent) offers(engine string) bool {
	_, distro := wsl.Split(engine)
	if distro != "" {
		return a.linuxes.has(distro)
	}
	return slices.Contains(a.engines(), engine)
}

// addedAs 是這個檔案已經新增成哪一項，沒有是 nil。
func (a *agent) addedAs(engine, file string) map[string]string {
	s, ok := a.registry.Added(engine, file)
	if !ok {
		return nil
	}
	return map[string]string{"id": s.ID, "name": s.Name}
}

func (a *agent) serveStacks(answer func(pattern string, h func(r *http.Request) (any, error))) {
	path := control.Path + "stack/"
	answer("GET "+control.Path+"stacks/look", func(r *http.Request) (any, error) {
		folder := strings.Trim(strings.TrimSpace(r.URL.Query().Get("folder")), `"`)
		if !filepath.IsAbs(folder) {
			return nil, refused(lang.T("請填寫完整路徑"))
		}
		files, err := stacks.Find(folder, a.registry.LookDepth())
		if err != nil {
			return nil, refused(lang.T("找不到這個資料夾"))
		}
		return map[string]any{"files": files}, nil
	})
	// 看一個檔案裡有什麼，填表單之前先問
	answer("GET "+control.Path+"stacks/read", func(r *http.Request) (any, error) {
		engine, file, folder := r.URL.Query().Get("engine"), r.URL.Query().Get("file"), r.URL.Query().Get("folder")
		if !filepath.IsAbs(file) && !strings.HasPrefix(file, "/") {
			return nil, refused(lang.T("請填寫完整路徑"))
		}
		_, distro := wsl.Split(engine)
		base := filepath.Base(file)
		if stacks.IsDockerfile(base) {
			b, err := os.ReadFile(wsl.Local(distro, file))
			if err != nil {
				return nil, refused(lang.T("找不到{file}", file))
			}
			inside, err := filepath.Rel(filepath.Dir(folder), filepath.Dir(file)) // shop/web 的叫 shop-web
			if err != nil || strings.HasPrefix(inside, "..") {
				inside = filepath.Base(filepath.Dir(file))
			}
			_, missing := os.Stat(filepath.Join(filepath.Dir(wsl.Local(distro, file)), ".env"))
			return map[string]any{"name": project.Slug(inside), "dockerfile": stacks.Read(string(b)), "envFile": missing == nil, "added": a.addedAs(engine, file)}, nil
		}
		if !stacks.IsCompose(base) || !wsl.Valid(engine) || !a.offers(engine) {
			return nil, refused(lang.T("找不到{file}", file))
		}
		_, _, _, wait := a.registry.Watching()
		ctx, cancel := context.WithTimeout(r.Context(), wait)
		defer cancel()
		plan, err := a.plans.fresh(ctx, engine, file)
		if err != nil {
			return nil, refused(err)
		}
		return map[string]any{"name": plan.Name, "services": plan.Services, "variables": a.args(engine, file, plan.Variables), "added": a.addedAs(engine, file)}, nil
	})
	answer("GET "+path+"{id}", func(r *http.Request) (any, error) {
		s, err := a.registry.Stack(r.PathValue("id"))
		if err != nil {
			return nil, refused(err)
		}
		return s, nil
	})
	// 下載新版之前先看會換掉哪些
	answer("GET "+path+"{id}/images", func(r *http.Request) (any, error) {
		s, err := a.registry.Stack(r.PathValue("id"))
		if err != nil {
			return nil, refused(err)
		}
		if !s.Dockerfile { // Dockerfile 的是 DevDomain 寫的，裡面都是使用者自己填的
			if err := onlyLocal(s.Engine, s.File); err != nil {
				return nil, refused(err)
			}
		}
		values, err := a.writeStack(s)
		if err != nil {
			return nil, refused(err)
		}
		_, _, _, wait := a.registry.Watching()
		ctx, cancel := context.WithTimeout(r.Context(), wait)
		defer cancel()
		list, err := containers.Images(ctx, s.Engine, a.registry.ComposeOf(s), s.Name, values, environOf(s), s.Services...)
		if err != nil {
			return nil, refused(err)
		}
		return map[string]any{"images": list}, nil
	})
	answer("GET "+path+"{id}/log", func(r *http.Request) (any, error) {
		s, err := a.registry.Stack(r.PathValue("id"))
		if err != nil {
			return nil, refused(err)
		}
		text, err := os.ReadFile(a.registry.StackPath(s.ID, ".log"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		return map[string]string{"text": string(text)}, nil
	})
	answer("POST "+control.Path+"stack", func(r *http.Request) (any, error) {
		var s registry.Stack
		if err := reply.Read(r, &s); err != nil {
			return nil, err
		}
		_, _, _, wait := a.registry.Watching()
		ctx, cancel := context.WithTimeout(r.Context(), wait)
		defer cancel()
		if s.Values == nil {
			s.Values = map[string]string{}
		}
		if err := a.checkStack(ctx, &s, a.plans.fresh); err != nil {
			return nil, refused(err)
		}
		if s.ID == "" { // 修改設定不會馬上啟動，不用擋
			if err := a.checkPorts(ctx, s); err != nil {
				return nil, refused(err)
			}
		}
		saved, err := a.registry.SaveStack(s)
		if err != nil {
			return nil, refused(err)
		}
		if _, err := a.writeStack(saved); err != nil { // 專案的設定要認得這個檔案
			return nil, err
		}
		say, kind := lang.T("新增 container {name}", saved.Name), events.Added
		if s.ID != "" {
			say, kind = lang.T("修改 container {name}", saved.Name), events.Changed
		}
		a.diary.note(control.ByWho(r), events.Event{Kind: kind, Say: say, Crate: a.registry.NeedOf(saved).Key()})
		return map[string]any{"id": saved.ID, "need": a.registry.NeedOf(saved)}, nil
	})
	answer("POST "+path+"{id}/{action}", func(r *http.Request) (any, error) {
		s, err := a.registry.Stack(r.PathValue("id"))
		if err != nil {
			return nil, refused(err)
		}
		switch action := r.PathValue("action"); action {
		case "cancel":
			if w := a.works.of(s.ID); w != nil && w.running() {
				if !w.cancel() {
					return nil, reply.Because(http.StatusConflict, errSwapping)
				}
				<-w.done
			}
		case "folder":
			_, distro := wsl.Split(s.Engine)
			if err := a.show(filepath.Dir(wsl.Local(distro, s.File))); err != nil {
				return nil, refused(err)
			}
		case "dismiss": // 關掉失敗的說明
			a.works.mu.Lock()
			if w := a.works.all[s.ID]; w != nil && !w.running() {
				delete(a.works.all, s.ID)
			}
			a.works.mu.Unlock()
		default:
			if _, err := a.work(s, action, control.ByWho(r)); err != nil {
				return nil, refused(err)
			}
		}
		return struct{}{}, nil
	})
	answer("DELETE "+path+"{id}", func(r *http.Request) (any, error) {
		s, err := a.registry.Stack(r.PathValue("id"))
		if err != nil {
			return nil, refused(err)
		}
		if w := a.works.of(s.ID); w != nil && w.running() {
			if !w.cancel() {
				return nil, reply.Because(http.StatusConflict, errSwapping)
			}
			<-w.done
		}
		if err := a.registry.DropStack(s.ID); err != nil {
			return nil, err
		}
		a.diary.note(control.ByWho(r), events.Event{Kind: events.Removed, Say: lang.T("從清單移除 container {name}", s.Name)})
		return struct{}{}, nil
	})
}
