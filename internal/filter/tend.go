package filter

import (
	"context"
	"maps"
	"slices"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
)

// Tend 每隔一段時間看一次：時間到的不再記，專案多了分支就一起記，切換分支之後清掉快取，太久沒看的內容丟掉。
// 做不到時用 report 說原因，過一陣子再試。
func (f *Filter) Tend(ctx context.Context, every time.Duration, report func(error)) {
	k := &keeping{f: f}
	for wait := every; ; {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if wait = every; k.check(ctx) != nil {
			if err := k.failed; ctx.Err() == nil {
				report(err)
			}
			wait = 15 * every
		}
	}
}

// keeping 是上一次看到的樣子。
type keeping struct {
	f      *Filter
	copies map[string]string // 專案目前使用哪一份
	idle   time.Time         // 什麼時候開始沒有在記
	failed error
}

func (k *keeping) check(ctx context.Context) error {
	k.failed = nil
	now := k.f.look()
	projects := k.projects(ctx, now)
	k.switched(now, projects)

	if k.f.engine.WatchExpired() || k.grown(projects) {
		k.failed = k.f.engine.Watch(ctx, func(all engine.Watching) {
			for key, x := range all {
				if hosts, ok := hostsOf(key, projects); ok {
					x.Hosts = hosts
					all[key] = x
				}
			}
		})
	}
	// 內容裡有 cookie 和密碼，不要一直留在記憶體
	switch keep := length(now.config.InspectFor); {
	case len(k.f.engine.Watching()) > 0 || k.f.records.empty():
		k.idle = time.Time{}
	case k.idle.IsZero():
		k.idle = time.Now()
	case time.Since(k.idle) > keep:
		k.f.Clear(nil)
	}
	return k.failed
}

// projects 是專案現在的狀態。沒有用到或問不到時是空的。
func (k *keeping) projects(ctx context.Context, now *settings) []registry.ProjectState {
	needed := slices.ContainsFunc(slices.Collect(maps.Keys(k.f.engine.Watching())), func(key string) bool { _, ok := engine.ProjectOf(key); return ok })
	for _, s := range now.sites {
		needed = needed || (s.Options.Cache && len(projectsOf(s)) > 0)
	}
	host := k.f.engine.Host(now.config)
	if !needed || host == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	state, err := host.State(ctx)
	if err != nil {
		return nil // 沒有在跑，畫面上會說
	}
	return state.Projects
}

func projectsOf(s *site) (out []string) {
	for _, a := range s.Actions() {
		if a.Type == config.TypeProject {
			out = append(out, a.Project)
		}
	}
	return out
}

func hostsOf(key string, projects []registry.ProjectState) ([]string, bool) {
	id, ok := engine.ProjectOf(key)
	i := slices.IndexFunc(projects, func(p registry.ProjectState) bool { return p.ID == id })
	if !ok || i < 0 {
		return nil, false
	}
	return view.Hosts(projects[i], ""), true
}

// grown 是正在記的專案多了或少了網域，例如剛建好一個 worktree。
func (k *keeping) grown(projects []registry.ProjectState) bool {
	for key, x := range k.f.engine.Watching() {
		if hosts, ok := hostsOf(key, projects); ok && !slices.Equal(hosts, x.Hosts) {
			return true
		}
	}
	return false
}

// switched 切換分支之後，存過的是另一個分支的內容。
func (k *keeping) switched(now *settings, projects []registry.ProjectState) {
	copies := map[string]string{}
	for _, p := range projects {
		copies[p.ID] = p.Now
	}
	for _, s := range now.sites {
		if s.Options.Cache && slices.ContainsFunc(projectsOf(s), func(id string) bool { old, known := k.copies[id]; return known && old != copies[id] }) {
			k.f.ClearCache(s.ID)
		}
	}
	if projects != nil {
		k.copies = copies
	}
}
