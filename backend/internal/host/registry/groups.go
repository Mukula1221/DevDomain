package registry

import (
	"crypto/rand"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"devdomain/internal/config"
	"devdomain/lang"
)

// Group 是常常一起啟動的一組專案和 container，和誰先誰後。
type Group struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Note       string   `json:"note"` // 使用者寫的說明
	Members    []Member `json:"members"`
	Containers []Supply `json:"containers"`
}

// Member 是群組裡的一個專案。
type Member struct {
	Project string `json:"project"`
	// Steps 是每個伺服器在第幾步，用 path 找，從 1 開始。之後多出來的伺服器沒有寫，跟著最後那一步
	Steps map[string]int `json:"steps"`
}

// Step 是某個伺服器在第幾步。
func (m Member) Step(server string) int {
	if n, ok := m.Steps[server]; ok {
		return n
	}
	return max(1, slices.Max(append(slices.Collect(maps.Values(m.Steps)), 1)))
}

// Supply 是群組裡的一個 container，或整個 compose 專案。
type Supply struct {
	Need
	Step int `json:"step"`
}

// SupplyState 是群組裡的 container 現在怎樣。
type SupplyState struct {
	NeedState
	Step int `json:"step"`

	Waiting bool   `json:"waiting"` // 正在啟動，或在等別人
	For     string `json:"for"`     // 在等誰，空白是正在啟動
	Stuck   bool   `json:"stuck"`   // 在等的有啟動失敗的
	Wrong   string `json:"wrong"`   // 啟動失敗的原因
	Job     string `json:"job"`     // 失敗的編號，關掉說明用

	waits lang.Words
	why   error
}

type GroupState struct {
	Group
	Containers []SupplyState `json:"containers"`
	Open       bool          `json:"open"` // 啟動過、還沒停止，而且裡面還有東西在跑。只有 container 的不用啟動過
}

const longestGroupName = 40

var errNoGroup = lang.T("找不到這個群組，可能已刪除")

func (r *Registry) group(id string) int {
	return slices.IndexFunc(r.data.Groups, func(g Group) bool { return g.ID == id })
}

func (g Group) has(project string) bool {
	return slices.ContainsFunc(g.Members, func(m Member) bool { return m.Project == project })
}

// Group 找一個群組。
func (r *Registry) Group(id string) (Group, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	i := r.group(id)
	if i < 0 {
		return Group{}, false
	}
	return r.data.Groups[i].clone(), true
}

func (g Group) clone() Group {
	g.Members, g.Containers = append([]Member{}, g.Members...), append([]Supply{}, g.Containers...)
	for i := range g.Members {
		g.Members[i].Steps = maps.Clone(g.Members[i].Steps)
	}
	return g
}

// SaveGroup 新增或修改群組，ID 空白是新增。
func (r *Registry) SaveGroup(g Group) (Group, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	g = g.clone()
	g.Name, g.Note = strings.TrimSpace(g.Name), config.CleanNote(g.Note)
	at := r.group(g.ID)
	if g.ID != "" && at < 0 {
		return g, errNoGroup
	}
	var ps config.Problems
	switch {
	case g.Name == "":
		ps = append(ps, config.NewProblem(g.ID, "name", lang.T("請填寫名稱")))
	case utf8.RuneCountInString(g.Name) > longestGroupName:
		ps = append(ps, config.NewProblem(g.ID, "name", lang.T("最多{n}個字", longestGroupName)))
	case slices.ContainsFunc(r.data.Groups, func(x Group) bool { return x.ID != g.ID && x.Name == g.Name }):
		ps = append(ps, config.NewProblem(g.ID, "name", lang.T("已有同名的群組")))
	}
	if message := config.NoteProblem(g.Note); message != nil {
		ps = append(ps, config.NewProblem(g.ID, "note", message))
	}
	seen := map[string]bool{}
	for _, m := range g.Members {
		if r.index(m.Project) < 0 || seen[m.Project] {
			ps = append(ps, config.NewProblem(g.ID, "members", lang.T("專案不存在或重複")))
			break
		}
		seen[m.Project] = true
	}
	if len(g.Members)+len(g.Containers) == 0 {
		ps = append(ps, config.NewProblem(g.ID, "members", lang.T("請加入專案或 container")))
	}
	message := clash(g.Containers)
	if message == nil && slices.ContainsFunc(g.Containers, func(x Supply) bool {
		return slices.ContainsFunc(r.cratesOf(x.Need), func(c Crate) bool { return c.Own })
	}) {
		message = lang.T("DevDomain 本身，無法在此操作") // 停止群組時會把自己關掉
	}
	if message != nil {
		ps = append(ps, config.NewProblem(g.ID, "containers", message))
	}
	if len(ps) > 0 {
		return g, ps
	}
	r.number(&g)
	if at < 0 {
		g.ID = strings.ToLower(rand.Text()[:8])
		r.data.Groups = append(r.data.Groups, g)
	} else {
		r.data.Groups[at] = g
	}
	r.unlink()
	return g.clone(), r.save()
}

// clash 是選的 container 哪裡不對。選了整個 compose，就不能再選裡面的其中一個，不然同一個會排在兩步。
func clash(list []Supply) *lang.Text {
	for i, x := range list {
		if message := x.problem(); message != nil {
			return message
		}
		for _, y := range list[:i] {
			whole, one := x.Need, y.Need
			if whole.Name != "" {
				whole, one = one, whole
			}
			one.Name = ""
			if x.same(y.Need) || (whole.Name == "" && one.File != "" && whole.same(one)) {
				return lang.T("container {name}重複", x.Title())
			}
		}
	}
	return nil
}

// number 把每個伺服器的步驟都寫出來，中間空的拿掉。
func (r *Registry) number(g *Group) {
	used := map[int]bool{}
	for i, m := range g.Members {
		steps := map[string]int{}
		for _, s := range r.data.Projects[r.index(m.Project)].Servers {
			steps[s.Path] = max(1, m.Step(s.Path))
			used[steps[s.Path]] = true
		}
		g.Members[i].Steps = steps
	}
	for i := range g.Containers {
		g.Containers[i].Step = max(1, g.Containers[i].Step)
		used[g.Containers[i].Step] = true
	}
	order := slices.Sorted(maps.Keys(used))
	for _, m := range g.Members {
		for path, step := range m.Steps {
			m.Steps[path] = slices.Index(order, step) + 1
		}
	}
	for i, x := range g.Containers {
		g.Containers[i].Step = slices.Index(order, x.Step) + 1
	}
}

// unlink 讓選了群組、但是已經不在裡面的專案改成只啟動自己。
func (r *Registry) unlink() {
	for i := range r.data.Projects {
		p := &r.data.Projects[i]
		if at := r.group(p.Group); at < 0 || !r.data.Groups[at].has(p.ID) {
			p.Group = ""
		}
	}
}

// DropGroup 刪除群組，專案不受影響。
func (r *Registry) DropGroup(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.group(id)
	if i < 0 {
		return errNoGroup
	}
	r.data.Groups = slices.Delete(r.data.Groups, i, i+1)
	delete(r.opened, id)
	r.unlink()
	return r.save()
}

// leaveGroups 把移除的專案從每個群組拿掉，空的群組一起刪。
func (r *Registry) leaveGroups(project string) {
	for i := range r.data.Groups {
		r.data.Groups[i].Members = slices.DeleteFunc(slices.Clone(r.data.Groups[i].Members), func(m Member) bool { return m.Project == project })
	}
	r.dropEmpty()
}

func (r *Registry) dropEmpty() {
	r.data.Groups = slices.DeleteFunc(r.data.Groups, func(g Group) bool { return len(g.Members)+len(g.Containers) == 0 })
	r.unlink()
}

// StepOf 是某個伺服器在群組的第幾步。不在群組裡、或不會跟著啟動的是 0。container 沒有專案，server 是它的 Ref。
func (r *Registry) StepOf(group, project, server string) int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if at := r.group(group); at >= 0 && project == "" {
		for _, x := range r.data.Groups[at].Containers {
			if x.Ref() == server {
				return x.Step
			}
		}
		return 0
	}
	at, i := r.group(group), r.index(project)
	if at < 0 || i < 0 || r.data.Projects[i].Off {
		return 0
	}
	p := r.data.Projects[i]
	j := p.server(server)
	if j < 0 || p.Servers[j].Skip || p.Servers[j].Away {
		return 0
	}
	for _, m := range r.data.Groups[at].Members {
		if m.Project == project {
			return m.Step(server)
		}
	}
	return 0
}

// GroupOf 是啟動這個專案時要一起啟動哪個群組，空白是只啟動自己。
func (r *Registry) GroupOf(project string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if i := r.index(project); i >= 0 {
		return r.data.Projects[i].Group
	}
	return ""
}

// SetOpen 記下群組啟動過，或已經停止。
func (r *Registry) SetOpen(id string, open bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if open {
		r.opened[id] = true
	} else {
		delete(r.opened, id)
	}
}

// Opened 是有沒有從這個群組啟動過，還沒停止。
func (r *Registry) Opened(id string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.opened[id]
}

func (r *Registry) groupStates() []GroupState {
	out := []GroupState{}
	for _, g := range r.data.Groups {
		g = g.clone()
		up := slices.ContainsFunc(g.Members, func(m Member) bool {
			return len(r.of(m.Project)) > 0 || slices.ContainsFunc(r.jobs, func(j Job) bool { return !j.Failed && j.Project == m.Project })
		})
		list := []SupplyState{}
		for _, x := range g.Containers {
			one := r.supplyState(x)
			up = up || one.Waiting || slices.ContainsFunc(r.cratesOf(x.Need), func(c Crate) bool { return c.State != "stopped" })
			list = append(list, one)
		}
		// 只有 container 的看有沒有在跑就好，可能是 Podman Desktop 打開的
		out = append(out, GroupState{g, list, up && (r.opened[g.ID] || len(g.Members) == 0)})
	}
	return out
}

func (r *Registry) supplyState(x Supply) SupplyState {
	out := SupplyState{NeedState: r.needState(x.Need), Step: x.Step}
	i := slices.IndexFunc(r.jobs, func(j Job) bool { return j.Project == "" && j.Server == x.Ref() })
	if i < 0 {
		return out
	}
	if j := r.jobs[i]; j.Failed {
		out.why, out.Job = j.Why, j.ID
		out.Wrong = lang.Say(lang.Source, j.Why)
	} else {
		out.Waiting, out.Stuck, out.waits = true, j.Stuck, r.names("", j.For)
		out.For = out.waits.In(lang.Source)
	}
	return out
}

// fromWith 把 0.26.1 以前的「一起啟動的專案」換成群組。With 留著不刪，更新失敗換回舊版時還讀得到。
func (r *Registry) fromWith() {
	r.data.Groups = []Group{}
	for i, p := range r.data.Projects {
		all := []string{p.ID}
		for j := 0; j < len(all); j++ {
			for _, next := range r.data.Projects[r.index(all[j])].With {
				if r.index(next) >= 0 && !slices.Contains(all, next) {
					all = append(all, next)
				}
			}
		}
		if len(all) < 2 {
			continue
		}
		at := slices.IndexFunc(r.data.Groups, func(g Group) bool {
			return len(g.Members) == len(all) && !slices.ContainsFunc(all, func(id string) bool { return !g.has(id) })
		})
		if at < 0 { // 互相勾選的只要一個群組
			g := Group{ID: strings.ToLower(rand.Text()[:8]), Name: p.Name}
			for _, id := range all {
				g.Members = append(g.Members, Member{Project: id})
			}
			r.number(&g)
			at, r.data.Groups = len(r.data.Groups), append(r.data.Groups, g)
		}
		r.data.Projects[i].Group = r.data.Groups[at].ID
	}
}
