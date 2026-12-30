package registry

import (
	"slices"
	"strings"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/host/project"
	"devdomain/lang"
)

// At 是哪個專案的哪一份的哪個伺服器。不是專案的是空的。
type At struct{ Project, Copy, Server string }

const (
	shortestIdle = time.Minute
	longestIdle  = 24 * time.Hour
)

// idleProblem 檢查「多久沒有人用就停掉」，空白是不停。
func idleProblem(text string) *lang.Text {
	if text == "" {
		return nil
	}
	if d, err := config.ParseDuration(text); err != nil || d < shortestIdle || d > longestIdle {
		return lang.T("必須介於 1m 到 24h，例如 30m。留空代表不停止")
	}
	return nil
}

// Extras 是使用者替專案打開的功能，跟網頁有關的。
type Extras struct {
	Console bool   // 把瀏覽器的錯誤寫進 log
	Branch  string // 要標示在網頁角落的分支，空白是不標示
}

// Extras 是這一份的網頁要加哪些功能。
func (r *Registry) Extras(at At) (x Extras) {
	r.mu.RLock()
	i := r.index(at.Project)
	if i < 0 {
		r.mu.RUnlock()
		return x
	}
	p := r.data.Projects[i]
	r.mu.RUnlock()
	x.Console = p.Console
	if !p.Badge {
		return x
	}
	x.Branch = titleOf(at.Copy).String()
	for _, c := range project.Copies(p.Folder) { // 分支隨時會換，要當場讀
		if c.Copy == at.Copy && c.Branch != "" {
			x.Branch = c.Branch
		}
	}
	return x
}

// Failed 是這一份從 DevDomain 啟動，但是沒有成功或自己停掉了。lines 是最後印出來的幾行，或還沒啟動就知道的原因。
func (r *Registry) Failed(at At) (lines []string, failed bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	i := slices.IndexFunc(r.jobs, func(j Job) bool { return j.Failed && j.Project == at.Project && j.Copy == at.Copy })
	if i < 0 {
		return nil, false
	}
	return slices.Clone(r.jobs[i].Lines), true
}

// WaitingFor 說明這一份在等誰。沒有在等別人是 nil。
func (r *Registry) WaitingFor(at At) *lang.Text {
	r.mu.RLock()
	defer r.mu.RUnlock()
	i := slices.IndexFunc(r.jobs, func(j Job) bool {
		return j.Waiting && len(j.For) > 0 && j.Project == at.Project && j.Copy == at.Copy && j.Server == at.Server
	})
	if i < 0 {
		return nil
	}
	names := r.names(at.Project, r.jobs[i].For)
	if r.jobs[i].Stuck {
		return lang.T("{names}啟動失敗，等待重試", names)
	}
	return lang.T("等待{names}就緒", names)
}

// names 是從某個專案的角度，怎麼稱呼這幾個 server。
func (r *Registry) names(from string, list []At) (out lang.Words) {
	for _, x := range list {
		if x.Project == from && from != "" {
			out = append(out, r.titleIn(x.Project, x.Server))
		} else {
			out = append(out, r.call(x.Project, "", x.Server))
		}
	}
	return out
}

// Wakes 是有人打開這一份的網頁時，要不要把它開起來。上次沒有啟動成功的不用再試，不然會一直重來。
func (r *Registry) Wakes(at At) bool {
	if _, failed := r.Failed(at); failed {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	i := r.index(at.Project)
	return i >= 0 && r.data.Projects[i].Wake && !r.data.Projects[i].Off
}

// WakeWait 是正在自動啟動時，網頁裡的程式最多等多久。沒有打開自動啟動的不等。
func (r *Registry) WakeWait(at At) time.Duration {
	r.mu.RLock()
	defer r.mu.RUnlock()
	i := r.index(at.Project)
	if i < 0 || !r.data.Projects[i].Wake {
		return 0
	}
	d, _ := config.ParseDuration(r.data.Settings.WakeWait) // 讀進來和存進來時都檢查過了
	return d
}

// Idles 是哪些專案太久沒有人用就要停掉，和要等多久，寫法跟使用者填的一樣。
func (r *Registry) Idles() map[string]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := map[string]string{}
	for _, p := range r.data.Projects {
		if p.Idle != "" {
			out[p.ID] = p.Idle
		}
	}
	return out
}

// Lean 是哪些專案會跟 id 一起啟動，也就是可能會用到它的。
func (r *Registry) Lean(id string) (on []string) {
	r.mu.RLock()
	var all []string
	open := slices.DeleteFunc(slices.Clone(r.data.Groups), func(g Group) bool { return !r.opened[g.ID] || !g.has(id) })
	for _, p := range r.data.Projects {
		if p.ID != id {
			all = append(all, p.ID)
		}
	}
	r.mu.RUnlock()
	return slices.DeleteFunc(all, func(other string) bool {
		return !slices.Contains(r.Together(other), id) && !slices.ContainsFunc(open, func(g Group) bool { return g.has(other) })
	})
}

// OnPort 是開在這個 port 的伺服器屬於誰，不是專案的是空的。
func (r *Registry) OnPort(port int) At {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, x := range r.running() {
		if x.Port == port {
			return x.at()
		}
	}
	return At{}
}

func (x Running) at() At { return At{idOf(x.Place.Main), x.Place.Copy, x.Place.Server} }

// OneLine 是放得進標頭的寫法，換行用 ⏎ 代替。
func OneLine(lines []string) string { return strings.Join(lines, "⏎") }
