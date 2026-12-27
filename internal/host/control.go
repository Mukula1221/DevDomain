package host

import (
	"context"
	"crypto/subtle"
	"net/http"
	"os"
	"path/filepath"

	"devdomain/internal/host/registry"
	"devdomain/internal/host/scan"
	"devdomain/internal/reply"
)

const (
	// ControlPath 底下是給管理程式和指令用的 API，其他路徑都是要轉送的連線。
	ControlPath = "/.devdomain/host/"
	TokenHeader = "X-DevDomain-Token"
)

// State 是 GET state 的內容。
type State struct {
	Version  string `json:"version"`
	Elevated bool   `json:"elevated"` // 用系統管理員身分在跑
	Started  int64  `json:"started"`  // 什麼時候開始跑的，用來分辨是不是重開過
	// 開在哪些 port。改過設定之後，要重開才會換成新的
	Port      int `json:"port"`
	HTTPSPort int `json:"httpsPort"`
	UIPort    int `json:"uiPort"` // 管理畫面，cmd 版沒有，是 0
	registry.State
}

// ours 是有幾個 server 是從 DevDomain 啟動的。
func (s State) ours() int {
	n := 0
	for _, p := range s.Projects {
		for _, c := range p.Copies {
			for _, x := range c.Servers {
				if x.Ours {
					n++
				}
			}
		}
	}
	return n
}

func (a *agent) handler(token string, quit context.CancelFunc) http.Handler {
	control := http.NewServeMux()
	answer := func(pattern string, h func(r *http.Request) (any, error)) {
		control.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			out, err := h(r)
			if err != nil {
				status, body, _ := reply.Fail(err)
				reply.JSON(w, status, body)
				return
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
	handle("GET "+ControlPath+"state", func(*http.Request) error { return nil })
	handle("POST "+ControlPath+"use", func(r *http.Request) error {
		var b struct{ Project, Copy string }
		if err := reply.Read(r, &b); err != nil {
			return err
		}
		return a.change(a.registry.Use(b.Project, b.Copy))
	})
	handle("PUT "+ControlPath+"project", func(r *http.Request) error {
		var p registry.Project
		if err := reply.Read(r, &p); err != nil {
			return err
		}
		return a.change(a.registry.Save(p))
	})
	handle("DELETE "+ControlPath+"project/{id}", func(r *http.Request) error {
		if err := a.forget(r.PathValue("id")); err != nil {
			return refused(err)
		}
		return a.refresh() // 還在跑的會馬上重新出現
	})
	handle("POST "+ControlPath+"assign", func(r *http.Request) error {
		var b struct {
			PID             int
			Project, Server string
		}
		if err := reply.Read(r, &b); err != nil {
			return err
		}
		return a.change(a.registry.Assign(b.PID, b.Project, b.Server))
	})
	handle("PUT "+ControlPath+"settings", func(r *http.Request) error {
		s := registry.DefaultSettings()
		if err := reply.Read(r, &s); err != nil {
			return err
		}
		defer a.poke()
		return a.registry.SaveSettings(s)
	})
	answer("POST "+ControlPath+"start", a.start)
	answer("POST "+ControlPath+"restart", a.restart)
	handle("POST "+ControlPath+"stop", a.stop)
	handle("DELETE "+ControlPath+"failure/{id}", func(r *http.Request) error {
		a.runner.Clear(r.PathValue("id"))
		a.syncJobs()
		return nil
	})
	answer("GET "+ControlPath+"log", a.log)
	answer("POST "+ControlPath+"attach", a.attach)
	handle("POST "+ControlPath+"quit", func(*http.Request) error { quit(); return nil })

	mux := http.NewServeMux()
	mux.HandleFunc(ControlPath, func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get(TokenHeader)), []byte(token)) != 1 {
			reply.JSON(w, http.StatusForbidden, reply.Error{Code: "failed", Message: "token 不對"})
			return
		}
		control.ServeHTTP(w, r)
	})
	mux.Handle("/", a.gate)
	return mux
}

func (a *agent) state() State {
	a.view.RLock()
	defer a.view.RUnlock()
	return State{Version: a.o.Version, Elevated: scan.Elevated(), Started: a.started, Port: a.o.Port, HTTPSPort: a.o.HTTPSPort, UIPort: a.o.UIPort, State: a.registry.State()}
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
	return reply.Because(http.StatusConflict, err.Error())
}

// forget 從清單移除專案，連同它的 log。
func (a *agent) forget(id string) error {
	logs, err := a.registry.Logs(id, "")
	if err != nil {
		return err
	}
	if err := a.registry.Forget(id); err != nil {
		return err
	}
	for _, j := range a.runner.Jobs() {
		if j.Project == id {
			a.runner.Clear(j.ID)
		}
	}
	a.syncJobs()
	return os.RemoveAll(filepath.Join(a.o.path("logs"), logs))
}
