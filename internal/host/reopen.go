package host

import (
	"cmp"
	"encoding/json"
	"maps"
	"os"
	"slices"
	"sync"
	"time"

	"devdomain/internal/events"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/runner"
	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

// memory 是重新打開之後還要知道的事。有變化就馬上寫進檔案，關機時不一定來得及。
type memory struct {
	file string

	mu   sync.Mutex
	data remembers
}

type remembers struct {
	Servers    []kept            `json:"servers"`    // 打開過、沒有被停掉的
	Use        map[string]string `json:"use"`        // 使用者選了哪個分支，用專案的編號找
	Groups     []string          `json:"groups"`     // 開著的群組
	Installing []string          `json:"installing"` // 套件還沒裝完的資料夾
}

// kept 是一個要恢復的 server。Turn 一樣的是一起啟動的，小的先。
type kept struct {
	Project string `json:"project"`
	Copy    string `json:"copy"`
	Server  string `json:"server"`
	Group   string `json:"group"`
	Turn    int    `json:"turn"`
}

func (k kept) is(project, copy, server string) bool {
	return k.Project == project && k.Copy == copy && k.Server == server
}

func openMemory(file string) *memory {
	m := &memory{file: file}
	b, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(b, &m.data)
	}
	if err != nil && !os.IsNotExist(err) { // 讀不到就當作沒有，不能因為這樣打不開
		logf("無法讀取{file}：{why}", file, err)
		m.data = remembers{}
	}
	return m
}

// change 改完之後寫進檔案。
func (m *memory) change(do func(*remembers)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	do(&m.data)
	b, err := json.MarshalIndent(m.data, "", "  ")
	if err == nil {
		err = filesys.WriteFile(m.file, b, 0o600)
	}
	if err != nil {
		logf("{why}", lang.T("無法寫入{file}：{why}", m.file, err))
	}
}

// installing 記下某個資料夾開始安裝套件，或已經裝好。
func (m *memory) installing(folder string, on bool) {
	m.change(func(d *remembers) {
		d.Installing = slices.DeleteFunc(d.Installing, func(x string) bool { return x == folder })
		if on {
			d.Installing = append(d.Installing, folder)
		}
	})
}

func (m *memory) halfway(folder string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Contains(m.data.Installing, folder)
}

// opened 記下打得開的 server。
func (m *memory) opened(j runner.Job) {
	m.change(func(d *remembers) {
		now := kept{j.Project, j.Copy, j.Server, j.Group, j.Turn}
		if i := slices.IndexFunc(d.Servers, func(k kept) bool { return k.is(j.Project, j.Copy, j.Server) }); i >= 0 {
			now.Group = cmp.Or(now.Group, d.Servers[i].Group) // 重試是單獨啟動的，下次還是要照群組的順序
			d.Servers = slices.Delete(d.Servers, i, i+1)
		}
		d.Servers = append(d.Servers, now)
	})
}

// gone 拿掉停掉的，不用再恢復。
func (m *memory) gone(is func(kept) bool) {
	m.change(func(d *remembers) { d.Servers = slices.DeleteFunc(d.Servers, is) })
}

func (m *memory) goneJobs(jobs []runner.Job) {
	m.gone(func(k kept) bool {
		return slices.ContainsFunc(jobs, func(j runner.Job) bool { return k.is(j.Project, j.Copy, j.Server) })
	})
}

// chose 記下使用者選了哪個分支。
func (m *memory) chose(project, copy string) {
	m.change(func(d *remembers) {
		if d.Use == nil {
			d.Use = map[string]string{}
		}
		d.Use[project] = copy
	})
}

// setOpen 記下群組啟動過，或已經停止。
func (a *agent) setOpen(id string, open bool) {
	if id == "" {
		return
	}
	a.registry.SetOpen(id, open)
	a.memory.change(func(d *remembers) {
		d.Groups = slices.DeleteFunc(d.Groups, func(x string) bool { return x == id })
		if open {
			d.Groups = append(d.Groups, id)
		}
	})
}

// recall 拿出上次的清單，要在別人可以啟動 server 之前呼叫。沒有打開設定就忘掉，不然之後打開時會恢復很久以前的。
func (a *agent) recall() (last remembers) {
	a.memory.mu.Lock()
	last = a.memory.data
	last.Use, last.Groups = maps.Clone(last.Use), slices.Clone(last.Groups) // 恢復的時候，使用者可能剛好在改
	a.memory.mu.Unlock()
	if a.upgrade.Switching() { // 伺服器由更新程式開回來，兩邊都做會重複。它不知道是從哪個群組開的
		for _, id := range last.Groups {
			a.registry.SetOpen(id, true)
		}
		return remembers{}
	}
	if !a.registry.Reopens() {
		a.memory.change(func(d *remembers) { d.Servers, d.Use, d.Groups = nil, nil, nil })
		return remembers{}
	}
	last.Servers = slices.SortedStableFunc(slices.Values(last.Servers), func(x, y kept) int { return x.Turn - y.Turn })
	return last
}

// restored 是恢復的結果。Failed 是哪幾個啟動失敗。
type restored struct {
	Ready, Waiting int
	Failed         []*lang.Text
}

// reopen 恢復上次執行中的。照原本啟動的先後一組一組排進去，順序相反的兩個群組才不會互相等。
func (a *agent) reopen(last remembers) {
	alone := slices.DeleteFunc(slices.Clone(last.Groups), func(id string) bool { // 只有 container 的群組，沒有伺服器會帶著它開
		g, ok := a.registry.Group(id)
		return !ok || len(g.Members) > 0
	})
	if len(last.Servers)+len(alone) == 0 {
		return
	}
	select { // 先看過有哪些已經在跑，例如用 Visual Studio 開的
	case <-a.ctx.Done():
		return
	case <-time.After(2 * a.registry.CheckEvery()):
	}
	if err := a.refresh(); err != nil {
		logf("{why}", err)
	}
	a.power.Lock()
	for _, id := range last.Groups {
		a.registry.SetOpen(id, true)
	}
	for i, j := 0, 0; i < len(last.Servers); i = j {
		first := last.Servers[i]
		for j = i; j < len(last.Servers) && last.Servers[j].Turn == first.Turn; j++ {
		}
		a.bringBack(last.Servers[i:j], first.Group)
	}
	for _, id := range alone {
		a.bringBack(nil, id)
	}
	for project, copy := range last.Use {
		if slices.ContainsFunc(last.Servers, func(k kept) bool { return k.Project == project && k.Copy == copy }) {
			a.registry.Use(project, copy) // 那個分支沒有開成功的話不能換過去
		}
	}
	a.apply()
	a.power.Unlock()
	if got, ok := a.settle(last.Servers); ok {
		a.restored <- got
	}
}

// bringBack 恢復一起啟動的一組。
func (a *agent) bringBack(servers []kept, group string) {
	c := chosen{turn: a.runner.NextTurn(), back: true}
	a.along(&c, group)
	var list []registry.Start
	for _, k := range servers {
		if a.registry.Up(registry.At{Project: k.Project, Copy: k.Copy, Server: k.Server}) {
			continue
		}
		got, err := a.registry.Plan(k.Project, k.Copy, []string{k.Server})
		if err != nil {
			a.diary.project(events.Self, events.Failed, k.Project, lang.T("未恢復{server}：{why}", a.registry.Call(k.Project, k.Copy, k.Server), err))
			a.memory.gone(func(x kept) bool { return x == k })
			continue
		}
		list = append(list, got...)
	}
	a.memory.change(func(d *remembers) { // 編號每次打開都從頭開始，換成新的才比得出先後
		for i := range d.Servers {
			if slices.Contains(servers, d.Servers[i]) {
				d.Servers[i].Turn = c.turn
			}
		}
	})
	a.launch(list, c, false)
}

// settle 等到每一個都有結果。
func (a *agent) settle(servers []kept) (got restored, ok bool) {
	for {
		got = restored{}
		jobs, pending := a.runner.Jobs(), 0
		waitsFor := a.waitsFor(jobs)
		for _, j := range jobs {
			if !slices.ContainsFunc(servers, func(k kept) bool { return k.is(j.Project, j.Copy, j.Server) }) {
				continue
			}
			switch _, stuck := waitsFor(j, forever); {
			case j.Failed:
				got.Failed = append(got.Failed, a.registry.Call(j.Project, j.Copy, j.Server))
			case j.Ready:
				got.Ready++
			case j.Waiting && stuck:
				got.Waiting++
			default:
				pending++
			}
		}
		if pending == 0 {
			return got, got.Ready+got.Waiting+len(got.Failed) > 0
		}
		select {
		case <-a.ctx.Done():
			return got, false
		case <-time.After(a.registry.CheckEvery()):
		}
	}
}
