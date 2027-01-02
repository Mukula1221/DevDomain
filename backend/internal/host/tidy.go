package host

import (
	"slices"
	"time"

	"devdomain/internal/edge"
	"devdomain/internal/events"
	"devdomain/internal/host/prepare"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/runner"
	"devdomain/lang"
)

// tidyEvery 是隔多久看一次有沒有資料夾不見了的伺服器。
const tidyEvery = time.Minute

// tidy 把資料夾已經刪掉、也沒有設定過的伺服器從清單拿掉，直到 ctx 結束。
func (a *agent) tidy() {
	last := map[registry.Stray]bool{}
	for a.ctx.Err() == nil {
		last = a.sweep(last)
		select {
		case <-a.ctx.Done():
		case <-time.After(tidyEvery):
		}
	}
}

// sweep 看一次。連續兩次都不見才拿掉，重新建置時資料夾會先刪再建。
// last 是上次不見的，值是已經決定留著，不用每次都問 git。回傳這次不見的。
func (a *agent) sweep(last map[registry.Stray]bool) map[registry.Stray]bool {
	links := a.edge.Linked()
	if links == nil { // 剛更新完，container 還沒說有哪些網域
		return nil
	}
	next := map[registry.Stray]bool{}
	gone := map[string][]string{}
	for _, s := range a.registry.Strays(func(project, server string) bool {
		return slices.Contains(links, edge.Linked{Project: project, Server: server})
	}) {
		keep, again := last[s]
		if again && !keep {
			if keep = a.returns(s); !keep {
				gone[s.Project] = append(gone[s.Project], s.Server)
				continue
			}
		}
		next[s] = keep
	}
	for id, servers := range gone {
		names := make([]*lang.Text, len(servers))
		for i, server := range servers {
			names[i] = a.registry.Call(id, "", server) // 移除之後就不知道叫什麼
		}
		if err := a.forget(id, servers); err != nil {
			logf("無法移除資料夾已刪除的伺服器：{why}", err)
			continue
		}
		a.diary.project(events.Self, events.Removed, id, lang.T("移除{what}，資料夾已刪除", lang.Join(names)))
	}
	if len(gone) > 0 {
		a.apply()
	}
	return next
}

// returns 是資料夾之後可能還會回來：git 收過的，切換分支就會出現。問不出來的也當作會。
func (a *agent) returns(s registry.Stray) bool {
	env, err := runner.Environment()
	if err != nil {
		return true
	}
	tracked, err := prepare.Tracked(a.ctx, env, s.Folder, s.Server)
	return tracked || err != nil
}
