package host

import (
	"context"
	"crypto/subtle"
	"net/http"
	"os"
	"path/filepath"
	"slices"

	"devdomain/internal/config"
	"devdomain/internal/events"
	"devdomain/internal/host/control"
	"devdomain/internal/host/login"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/runner"
	"devdomain/internal/host/scan"
	"devdomain/internal/host/view"
	"devdomain/internal/reply"
	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

// maxReach 是一次最多檢查幾個 port 和資料夾。每個都要真的試一次。
const maxReach = 500

func (a *agent) handler(token string, quit context.CancelFunc) http.Handler {
	api := http.NewServeMux()
	answer := func(pattern string, h func(r *http.Request) (any, error)) {
		api.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			a.remember(r)
			c := a.speaks(r)
			out, err := h(r)
			if err != nil {
				status, body, _ := reply.Fail(err)
				reply.JSON(w, status, body.Said(c))
				return
			}
			if x, ok := out.(interface{ Said(lang.Code) any }); ok {
				out = x.Said(c)
			}
			reply.JSON(w, http.StatusOK, out)
		})
	}
	// 大部分的操作做完都回傳最新的狀態
	handle := func(pattern string, h func(r *http.Request) error) {
		answer(pattern, func(r *http.Request) (any, error) {
			if err := h(r); err != nil {
				return nil, err
			}
			return a.state(), nil
		})
	}
	handle("GET "+control.Path+"state", func(*http.Request) error { return nil })
	handle("POST "+control.Path+"use", func(r *http.Request) error {
		var b struct{ Project, Copy string }
		if err := reply.Read(r, &b); err != nil {
			return err
		}
		return a.change(a.use(b.Project, b.Copy, control.ByWho(r)))
	})
	handle("PUT "+control.Path+"project", func(r *http.Request) error {
		var p registry.Project
		if err := reply.Read(r, &p); err != nil {
			return err
		}
		before := a.now(p.ID)
		if err := a.registry.Save(p); err != nil {
			return refused(err)
		}
		by, now := control.ByWho(r), a.now(p.ID)
		switch {
		case before.Off == now.Off:
			a.diary.project(by, events.Changed, p.ID, lang.T("修改專案{name}", now.Name))
		case now.Off:
			a.diary.project(by, events.Paused, p.ID, lang.T("暫停專案{name}", now.Name))
		default:
			a.diary.project(by, events.Resumed, p.ID, lang.T("恢復專案{name}", now.Name))
		}
		a.diary.seen(p.ID)
		return a.change(nil)
	})
	answer("POST "+control.Path+"inspect", func(r *http.Request) (any, error) {
		var b struct{ Folder string }
		if err := reply.Read(r, &b); err != nil {
			return nil, err
		}
		return a.registry.Inspect(b.Folder)
	})
	answer("POST "+control.Path+"project", func(r *http.Request) (any, error) {
		var n registry.Addition
		if err := reply.Read(r, &n); err != nil {
			return nil, err
		}
		added, err := a.registry.Add(n)
		if err := a.change(err); err != nil {
			return nil, err
		}
		if added.New {
			a.diary.project(control.ByWho(r), events.Added, added.Project, lang.T("新增專案{name}", a.now(added.Project).Name))
		} else {
			a.diary.project(control.ByWho(r), events.Added, added.Project, lang.T("新增伺服器{server}", a.registry.Call(added.Project, "", added.Server)))
		}
		a.diary.seen(added.Project)
		return added, nil
	})
	answer("POST "+control.Path+"pick", func(*http.Request) (any, error) {
		if !a.choosing.TryLock() {
			return nil, reply.Because(http.StatusConflict, lang.T("選擇資料夾的視窗已開啟"))
		}
		defer a.choosing.Unlock()
		folder, err := a.choose()
		if err != nil {
			return nil, refused(err)
		}
		return control.Picked{Folder: folder}, nil
	})
	handle("DELETE "+control.Path+"project/{id}", func(r *http.Request) error {
		id, servers := r.PathValue("id"), r.URL.Query()["server"]
		name, gone := a.now(id).Name, []*lang.Text{}
		for _, server := range servers {
			gone = append(gone, a.registry.Call(id, "", server)) // 移除之後就不知道叫什麼
		}
		if err := a.forget(id, servers); err != nil {
			return refused(err)
		}
		if a.now(id).ID == "" {
			gone = []*lang.Text{lang.T("專案{name}", name)}
		}
		for _, what := range gone {
			a.diary.project(control.ByWho(r), events.Removed, id, lang.T("移除{what}", what))
		}
		a.diary.seen(id)
		if a.now(id).ID == "" { // 移除之後，畫面上就沒有地方可以關掉分享了
			a.unshare(control.ByWho(r), func(x view.Share) bool { return x.Of != view.ProjectKey+id })
		}
		return a.refresh() // 還在跑的會馬上重新出現
	})
	handle("POST "+control.Path+"assign", func(r *http.Request) error {
		var b struct {
			PID             int
			Project, Server string
		}
		if err := reply.Read(r, &b); err != nil {
			return err
		}
		if err := a.registry.Assign(b.PID, b.Project, b.Server); err != nil {
			return refused(err)
		}
		a.diary.project(control.ByWho(r), events.Changed, b.Project, lang.T("指定執行中的程式為{server}", a.registry.Call(b.Project, "", b.Server)))
		return a.change(nil)
	})
	handle("PUT "+control.Path+"settings", func(r *http.Request) error {
		s := registry.DefaultSettings()
		entry := a.login()
		s.Login = a.canLogin() && entry.On()
		if err := reply.Read(r, &s); err != nil {
			return err
		}
		defer a.poke()
		defer signal(a.boxes.wake)
		if err := a.registry.SaveSettings(s); err != nil {
			return err
		}
		if a.canLogin() && s.Login != entry.On() {
			if err := entry.Set(s.Login); err != nil {
				return config.Problems{config.NewProblem("", "host.login", lang.T("無法變更 Windows 的設定：{why}", err))}
			}
		}
		a.diary.project(control.ByWho(r), events.Settings, "", lang.T("修改自動偵測的設定"))
		return nil
	})
	answer("GET "+control.Path+"events", a.happened)
	answer("DELETE "+control.Path+"events", func(r *http.Request) (any, error) {
		return struct{}{}, a.diary.log.Clear(control.ByWho(r))
	})
	answer("POST "+control.Path+"start", a.start)
	answer("POST "+control.Path+"restart", a.restart)
	handle("POST "+control.Path+"stop", a.stop)
	handle("POST "+control.Path+"proceed", a.skip)
	a.serveGroups(answer)
	a.serveContainers(answer)
	a.serveStacks(answer)
	answer("POST "+control.Path+"check/{what}", a.check)
	answer("GET "+control.Path+"ignored", a.ignored)
	handle("DELETE "+control.Path+"failure/{id}", func(r *http.Request) error {
		if j, ok := a.runner.Job(r.PathValue("id")); ok && j.Failed { // 沒有在跑的沒有「停止」可以按，關閉就是不要了
			a.memory.goneJobs([]runner.Job{j})
		}
		a.runner.Clear(r.PathValue("id"))
		a.syncJobs()
		a.proceed() // 後面的可能在等這一個
		return nil
	})
	answer("GET "+control.Path+"log", a.log)
	answer("GET "+control.Path+"log/at", a.logAt)
	answer("POST "+control.Path+"locate", func(r *http.Request) (any, error) {
		var b struct{ Folder string }
		if err := reply.Read(r, &b); err != nil {
			return nil, err
		}
		id, copy, err := a.registry.Find(b.Folder)
		if err != nil {
			return nil, refused(a.advise(err))
		}
		return map[string]string{"project": id, "copy": copy}, nil
	})
	answer("POST "+control.Path+"attach", a.attach)
	handle("POST "+control.Path+"open", func(r *http.Request) error {
		var b struct{ Project, Copy string }
		if err := reply.Read(r, &b); err != nil {
			return err
		}
		folder, err := a.registry.Folder(b.Project, b.Copy) // 只打得開清單上的，位置不能由對方給
		if err != nil {
			return refused(err)
		}
		return a.show(folder)
	})
	answer("POST "+control.Path+"reach", func(r *http.Request) (any, error) {
		var b control.Reach
		if err := reply.Read(r, &b); err != nil {
			return nil, err
		}
		if len(b.Ports)+len(b.Folders) > maxReach {
			return nil, reply.Because(http.StatusUnprocessableEntity, lang.T("請求過多"))
		}
		return control.Reach{Ports: a.gate.Open(r.Context(), b.Ports), Folders: a.gate.Folders(b.Folders)}, nil
	})
	answer("POST "+control.Path+"ports", a.watchPorts)
	handle("POST "+control.Path+"update", func(r *http.Request) error {
		var b struct {
			Version string
			Prepare bool // 只下載，還不換上
		}
		if err := reply.Read(r, &b); err != nil {
			return err
		}
		if err := a.upgrade.Start(b.Version, b.Prepare); err != nil {
			return refused(err)
		}
		return nil
	})
	handle("DELETE "+control.Path+"update", func(*http.Request) error { a.upgrade.Clear(); return nil })
	handle("POST "+control.Path+"quit", func(*http.Request) error { quit(); return nil })
	a.serveStorage(answer)
	a.serveEdge(api)
	a.serveShares(answer, handle)

	allowed := func(r *http.Request) bool {
		return subtle.ConstantTimeCompare([]byte(r.Header.Get(control.TokenHeader)), []byte(token)) == 1
	}
	mux := http.NewServeMux()
	mux.HandleFunc(control.Path, func(w http.ResponseWriter, r *http.Request) {
		if !allowed(r) {
			reply.JSON(w, http.StatusForbidden, reply.New("failed", "", lang.T("token 錯誤")).Said(a.speaks(r)))
			return
		}
		api.ServeHTTP(w, r)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if !allowed(r) { // 只有 Caddy 能說要接到哪裡，不然惡意網站可以借這裡連到任何 port
			r.Header.Del(control.ToHeader)
			r.Header.Del(control.WaitHeader)
		}
		r.Header.Del(control.TokenHeader) // 不能交給開發 server
		a.gate.ServeHTTP(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method != http.MethodConnect: // CONNECT 沒有路徑，mux 分不出來
			mux.ServeHTTP(w, r)
		case allowed(r):
			a.tunnel(w, r)
		default:
			http.Error(w, "DevDomain: token", http.StatusForbidden)
		}
	})
}

// login 是登入 Windows 時要執行的那一項。
func (a *agent) login() login.Entry {
	return login.For(a.o.LoginKey, filepath.Join(a.o.Dir, "devdomain-host.exe"), a.o.Container)
}

// canLogin 整體測試時不能動使用者的。
func (a *agent) canLogin() bool { return login.Supported && (a.o.Only == "" || a.o.LoginKey != "") }

func (a *agent) state() view.State {
	latest := a.runner.Latest()
	a.view.RLock()
	defer a.view.RUnlock()
	s := view.State{Version: a.o.Version, Elevated: scan.Elevated(), Started: a.started, Port: a.o.Port, HTTPSPort: a.o.HTTPSPort, UIPort: a.o.UIPort, Update: a.upgrade.State(), Shares: a.shares.List(), Stacks: a.stackNews(), State: a.registry.State()}
	if s.CanLogin = a.canLogin(); s.CanLogin {
		s.Settings.Login = a.login().On()
	}
	if disk, err := filesys.DiskOf(a.o.Dir); err == nil {
		s.Disk = disk
	}
	if newer := a.newer.Load(); newer != nil {
		s.Update.Newer = *newer
	}
	for _, p := range s.Projects {
		for _, c := range p.Copies {
			for i, one := range c.Servers {
				if one.State == "starting" {
					c.Servers[i].Line = latest[[3]string{p.ID, registry.CopyName(c.Key), one.Path}]
				}
			}
		}
	}
	return s
}

// change 改完之後馬上套用到 port。
func (a *agent) change(err error) error {
	if err != nil {
		return refused(err)
	}
	a.apply()
	return nil
}

// refused 是使用者的操作不成立，不是程式出錯。欄位的錯誤有自己的格式，照原樣往上拋。
func refused(err error) error {
	if _, _, known := reply.Fail(err); known {
		return err
	}
	return reply.Because(http.StatusConflict, err)
}

// forget 從清單移除專案，連同 log。有寫 servers 就只移除那幾個。
func (a *agent) forget(id string, servers []string) error {
	whole, err := a.registry.Logs(id, "")
	if err != nil {
		return err
	}
	var logs []string
	for _, server := range servers {
		folder, err := a.registry.Logs(id, server)
		if err != nil {
			return err
		}
		logs = append(logs, folder)
	}
	if err := a.registry.Forget(id, servers...); err != nil {
		return err
	}
	if _, err := a.registry.Logs(id, ""); err != nil { // 專案也不在了
		logs = []string{whole}
	}
	for _, j := range a.runner.Jobs() {
		if j.Project == id && (len(servers) == 0 || slices.Contains(servers, j.Server)) {
			a.runner.Clear(j.ID)
		}
	}
	a.memory.gone(func(k kept) bool { return k.Project == id && (len(servers) == 0 || slices.Contains(servers, k.Server)) })
	a.syncJobs()
	for _, folder := range logs {
		if err := os.RemoveAll(filepath.Join(a.o.Path("logs"), folder)); err != nil {
			return err
		}
	}
	return nil
}
