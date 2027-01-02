package host

import (
	"net/http"
	"slices"

	"devdomain/internal/events"
	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
	"devdomain/internal/reply"
	"devdomain/lang"
)

func (a *agent) serveGroups(answer func(pattern string, h func(r *http.Request) (any, error))) {
	answer("POST "+control.Path+"group", func(r *http.Request) (any, error) {
		var g registry.Group
		if err := reply.Read(r, &g); err != nil {
			return nil, err
		}
		saved, err := a.registry.SaveGroup(g)
		if err != nil {
			return nil, refused(err)
		}
		if g.ID == "" {
			a.diary.project(control.ByWho(r), events.Added, "", lang.T("新增群組{name}", saved.Name))
		} else {
			a.diary.project(control.ByWho(r), events.Changed, "", lang.T("修改群組{name}", saved.Name))
		}
		signal(a.restock)
		a.proceed() // 還在等的馬上照新的順序
		return a.groupAnswer(saved.ID), nil
	})
	answer("DELETE "+control.Path+"group/{id}", func(r *http.Request) (any, error) {
		g, _ := a.registry.Group(r.PathValue("id"))
		if err := a.registry.DropGroup(g.ID); err != nil {
			return nil, refused(err)
		}
		a.diary.project(control.ByWho(r), events.Removed, "", lang.T("刪除群組{name}", g.Name))
		a.proceed()
		return a.groupAnswer(""), nil
	})
	answer("POST "+control.Path+"group/{id}/start", a.startGroup)
	answer("POST "+control.Path+"group/{id}/stop", a.stopGroup)
}

func (a *agent) groupAnswer(id string) view.GroupAnswer {
	return view.GroupAnswer{State: a.state(), ID: id, Started: []registry.At{}, Skipped: []reply.Error{}, Kept: []view.Kept{}}
}

func membersOf(g registry.Group) (ids []string) {
	for _, m := range g.Members {
		ids = append(ids, m.Project)
	}
	return ids
}

var errNoGroup = lang.T("找不到這個群組，可能已刪除")

func (a *agent) startGroup(r *http.Request) (any, error) {
	g, ok := a.registry.Group(r.PathValue("id"))
	if !ok {
		return nil, refused(errNoGroup)
	}
	a.power.Lock()
	defer a.power.Unlock()
	if err := a.refresh(); err != nil { // 剛停掉的可能還記著在跑
		return nil, err
	}
	c := chosen{who: control.ByWho(r)}
	a.along(&c, g.ID)
	list, _, skipped := a.gather(membersOf(g))
	if len(list)+len(skipped)+len(c.needs) == 0 {
		return nil, refused(lang.T("{name}都已在執行", g.Name))
	}
	a.launch(list, c, false)
	a.apply()
	answer := a.groupAnswer(g.ID)
	answer.Skipped = append(answer.Skipped, skipped...)
	for _, n := range c.needs {
		answer.Started = append(answer.Started, registry.At{Server: n.Ref()})
	}
	for _, s := range list {
		answer.Started = append(answer.Started, registry.At{Project: s.Project, Copy: s.Copy, Server: s.Server})
	}
	return answer, nil
}

// stopGroup 停掉群組裡從 DevDomain 啟動的伺服器和全部的 container。別的開著的群組也在用的留著。
func (a *agent) stopGroup(r *http.Request) (any, error) {
	g, ok := a.registry.Group(r.PathValue("id"))
	if !ok {
		return nil, refused(errNoGroup)
	}
	a.setOpen(g.ID, false)
	kept, left := []view.Kept{}, membersOf(g)
	for _, other := range a.registry.State().Groups {
		if !other.Open {
			continue
		}
		left = slices.DeleteFunc(left, func(id string) bool {
			used := slices.Contains(membersOf(other.Group), id) && a.now(id).Up
			if used {
				kept = append(kept, view.Kept{Project: a.now(id).Name, Group: other.Name})
			}
			return used
		})
	}
	var ids []string
	for _, j := range a.runner.Jobs() {
		if !j.Failed && slices.Contains(left, j.Project) && (j.Group == g.ID || j.Copy == registry.CopyName(a.now(j.Project).Now)) {
			ids = append(ids, j.ID)
		}
	}
	a.stopNoted(chosen{who: control.ByWho(r)}, append(ids, a.unfetch(g)...)...)
	if err := a.refresh(); err != nil {
		return nil, err
	}
	still, err := a.stopSupplies(g, control.ByWho(r))
	if err != nil {
		return nil, refused(err)
	}
	kept = append(kept, still...)
	answer := a.groupAnswer(g.ID)
	answer.Kept = kept
	return answer, nil
}
