package engine

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/host/control"
	"devdomain/internal/hostaddr"
	"devdomain/lang"
)

// Reach 檢查所有目標連不連得到，回傳「目標 → 結果」。暫停的不檢查，專案的狀態 devdomain-host 另外會說。
func (e *Engine) Reach(ctx context.Context, c config.Config) map[string]string {
	through, direct, folders := map[int]bool{}, map[string]config.Target{}, map[string]bool{}
	relayed := e.env(c.Settings).RelayDir != ""
	add := func(a *config.Action) {
		if port, ok := a.Through(); ok {
			through[port] = true
			return
		}
		if a.OnComputer() {
			folders[a.Folder] = true
		}
		if a.Type != config.TypeProxy {
			return
		}
		for _, raw := range a.Targets {
			t, err := config.ParseTarget(raw)
			switch {
			case err != nil:
			case t.Local && relayed && a.Splits(): // 好幾個目標時，每一個都由 devdomain-host 接過去
				through[t.Port] = true
			default:
				direct[t.String()] = t
			}
		}
	}
	for _, s := range c.Sites {
		if c.Paused || s.Paused {
			continue
		}
		for _, a := range s.Actions() {
			add(a)
		}
	}

	host, _ := e.HostAddress(c.Settings)
	out := map[string]string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	check := func(t config.Target) { // container 自己連
		wg.Go(func() {
			state := hostaddr.Check(ctx, t, host)
			mu.Lock()
			defer mu.Unlock()
			out[t.String()] = state
		})
	}
	ports := maps.Clone(through)
	for _, t := range direct {
		check(t)
		if t.Local {
			ports[t.Port] = true
		}
	}
	seen, asked := e.ask(ctx, c.Settings, control.Reach{Ports: slices.Sorted(maps.Keys(ports)), Folders: slices.Sorted(maps.Keys(folders))})
	if !asked { // 沒有 devdomain-host
		for port := range through {
			check(config.Target{Host: "localhost", Port: port, Local: true})
		}
	}
	wg.Wait()
	for port := range ports {
		name := config.Target{Host: "localhost", Port: port}.String()
		switch up := slices.Contains(seen.Ports, port); {
		case !asked || out[name] == hostaddr.Reachable:
		case through[port] && up:
			out[name] = hostaddr.Reachable
		case up:
			out[name] = hostaddr.Hidden
		case through[port]:
			out[name] = hostaddr.Refused
		}
	}
	for folder := range folders {
		switch {
		case !asked: // 不知道在不在
		case slices.Contains(seen.Folders, folder):
			out[folder] = hostaddr.Reachable
		default:
			out[folder] = hostaddr.Gone
		}
	}
	return out
}

// askLimit 是最多等 devdomain-host 多久。它每個 port 最多試 2 秒，再久就是卡住了。
var askLimit = 4 * time.Second

// ask 問 devdomain-host 哪些 port 連得到、哪些資料夾還在。問不到時 asked 是 false。
func (e *Engine) ask(ctx context.Context, s config.Settings, want control.Reach) (got control.Reach, asked bool) {
	host := e.Host(s)
	if host == nil || len(want.Ports)+len(want.Folders) == 0 {
		return got, false
	}
	ctx, cancel := context.WithTimeout(ctx, askLimit)
	defer cancel()
	err := host.Call(ctx, http.MethodPost, "reach", want, &got)
	return got, err == nil
}

// checkFolders 檢查剛選的資料夾。跟存著的一樣就不檢查，外接硬碟沒插時還是可以改其他設定。
func (e *Engine) checkFolders(ctx context.Context, c config.Config, site config.Site) error {
	before := map[string]config.Action{}
	if i := c.SiteIndex(site.ID); i >= 0 {
		before[""] = c.Sites[i].Action
		for _, r := range c.Sites[i].Rules {
			before[r.Key()] = r.Action
		}
	}
	var ps config.Problems
	report := func(field string, message *lang.Text) {
		ps = append(ps, config.NewProblem(site.ID, field, message))
	}
	fields := map[string][]string{} // 要問還在不在的資料夾，和它們在哪幾個欄位
	for i, a := range site.Actions() {
		field, at := "folder", ""
		if i > 0 {
			field, at = fmt.Sprintf("rules[%d].folder", i-1), site.Rules[i-1].Key()
		}
		old, known := before[at]
		switch {
		case a.Type != config.TypeFiles, known && old.Type == a.Type && old.Folder == a.Folder:
		case a.Folder == "" && !site.Paused && e.Host(c.Settings) != nil:
			report(field, lang.T("還沒選資料夾"))
		case a.OnComputer() && e.Host(c.Settings) == nil:
			report(field, lang.T("這樣啟動的 DevDomain 看不到電腦上的資料夾，只能選 sites 裡面的"))
		case a.OnComputer():
			fields[a.Folder] = append(fields[a.Folder], field)
		}
	}
	if seen, asked := e.ask(ctx, c.Settings, control.Reach{Folders: slices.Sorted(maps.Keys(fields))}); asked {
		for folder, list := range fields {
			if !slices.Contains(seen.Folders, folder) {
				for _, field := range list {
					report(field, lang.T("找不到這個資料夾"))
				}
			}
		}
	}
	if len(ps) > 0 {
		return ps
	}
	return nil
}
