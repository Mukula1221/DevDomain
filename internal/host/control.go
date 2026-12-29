package host

import (
	"context"
	"crypto/subtle"
	"net/http"
	"os"
	"path/filepath"
	"slices"

	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/scan"
	"devdomain/internal/host/view"
	"devdomain/internal/reply"
	"devdomain/lang"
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
		return a.change(a.registry.Use(b.Project, b.Copy))
	})
	handle("PUT "+control.Path+"project", func(r *http.Request) error {
		var p registry.Project
		if err := reply.Read(r, &p); err != nil {
			return err
		}
		return a.change(a.registry.Save(p))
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
		return added, nil
	})
	answer("POST "+control.Path+"pick", func(*http.Request) (any, error) {
		if !a.choosing.TryLock() {
			return nil, reply.Because(http.StatusConflict, lang.T("選資料夾的視窗已經開著了"))
		}
		defer a.choosing.Unlock()
		folder, err := a.choose()
		if err != nil {
			return nil, refused(err)
		}
		return control.Picked{Folder: folder}, nil
	})
	handle("DELETE "+control.Path+"project/{id}", func(r *http.Request) error {
		if err := a.forget(r.PathValue("id"), r.URL.Query()["server"]); err != nil {
			return refused(err)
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
		return a.change(a.registry.Assign(b.PID, b.Project, b.Server))
	})
	handle("PUT "+control.Path+"settings", func(r *http.Request) error {
		s := registry.DefaultSettings()
		if err := reply.Read(r, &s); err != nil {
			return err
		}
		defer a.poke()
		return a.registry.SaveSettings(s)
	})
	answer("POST "+control.Path+"start", a.start)
	answer("POST "+control.Path+"restart", a.restart)
	handle("POST "+control.Path+"stop", a.stop)
	handle("DELETE "+control.Path+"failure/{id}", func(r *http.Request) error {
		a.runner.Clear(r.PathValue("id"))
		a.syncJobs()
		return nil
	})
	answer("GET "+control.Path+"log", a.log)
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
			return nil, reply.Because(http.StatusUnprocessableEntity, lang.T("一次問太多"))
		}
		return control.Reach{Ports: a.gate.Open(r.Context(), b.Ports), Folders: a.gate.Folders(b.Folders)}, nil
	})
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

	allowed := func(r *http.Request) bool {
		return subtle.ConstantTimeCompare([]byte(r.Header.Get(control.TokenHeader)), []byte(token)) == 1
	}
	mux := http.NewServeMux()
	mux.HandleFunc(control.Path, func(w http.ResponseWriter, r *http.Request) {
		if !allowed(r) {
			reply.JSON(w, http.StatusForbidden, reply.New("failed", "", lang.T("token 不對")).Said(a.speaks(r)))
			return
		}
		api.ServeHTTP(w, r)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if !allowed(r) {
			r.Header.Del(control.ToHeader) // 只有 Caddy 能說要接到哪裡，不然惡意網站可以借這裡連到任何 port
		}
		r.Header.Del(control.TokenHeader) // 不能交給開發 server
		a.gate.ServeHTTP(w, r)
	})
	return mux
}

func (a *agent) state() view.State {
	latest := a.runner.Latest()
	a.view.RLock()
	defer a.view.RUnlock()
	s := view.State{Version: a.o.Version, Elevated: scan.Elevated(), Started: a.started, Port: a.o.Port, HTTPSPort: a.o.HTTPSPort, UIPort: a.o.UIPort, Update: a.upgrade.State(), State: a.registry.State()}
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
	a.syncJobs()
	for _, folder := range logs {
		if err := os.RemoveAll(filepath.Join(a.o.Path("logs"), folder)); err != nil {
			return err
		}
	}
	return nil
}
