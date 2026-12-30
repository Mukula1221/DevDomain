package registry

import (
	"cmp"
	"errors"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"devdomain/internal/host/project"
	"devdomain/internal/reply"
	"devdomain/lang"
)

// State 是畫面和指令要的全部資料。
type State struct {
	Settings Settings       `json:"settings"`
	Projects []ProjectState `json:"projects"` // 有在跑的在前面
	Groups   []GroupState   `json:"groups"`
	Unknown  []Unknown      `json:"unknown"`

	Containers []Container `json:"containers"` // 沒有打開就是空的
	Notes      []Note      `json:"notes"`      // container 的說明
}

type ProjectState struct {
	Project
	Title     string     `json:"title"`  // 資料夾名稱。跟網域一樣時是空白，不用重複顯示
	Now       string     `json:"now"`    // 目前使用哪一份，主資料夾是 main
	Picked    bool       `json:"picked"` // 是使用者選的，不是自動決定的
	Copies    []Copy     `json:"copies"`
	Conflicts []Conflict `json:"conflicts"`
	Failures  []Failure  `json:"failures"`
	Folders   []Folder   `json:"folders"` // 可以啟動的每一份，不管有沒有在跑
	// Guesses 是自動判斷的啟動指令，用 server 的 path 找
	Guesses map[string]string `json:"guesses"`
	Missing []string          `json:"missing"` // 按「啟動」會開起來的 server
	Gone    bool              `json:"gone"`    // 專案的資料夾不見了，可能刪掉、移走，或外接硬碟沒有插
}

// Folder 是專案的主資料夾或某個 worktree。
type Folder struct {
	Key    string `json:"key"`
	Title  string `json:"title"`
	Branch string `json:"branch"`
}

// Failure 是從 DevDomain 啟動，但是自己結束的 server。
type Failure struct {
	Job   string   `json:"job"`
	Copy  string   `json:"copy"`
	Title string   `json:"title"`
	Path  string   `json:"path"`
	Ran   bool     `json:"ran"` // 曾經打得開，後來才結束
	Code  int      `json:"code"`
	Lines []string `json:"lines"` // 最後印出來的幾行，或還沒啟動就知道的原因
	Log   bool     `json:"log"`   // 看得到完整的 log
	Fix   string   `json:"fix"`   // 可以直接幫忙的：install 是安裝套件，command 是去填啟動指令

	why error // Lines 是原因時的原文，換語言用
}

// Copy 是正在跑或正在啟動的一份：主資料夾或某個 worktree。
type Copy struct {
	Key     string       `json:"key"`
	Title   string       `json:"title"`
	Branch  string       `json:"branch"`
	Domain  string       `json:"domain"` // 固定接到這一份的網域
	Servers []CopyServer `json:"servers"`
}

type CopyServer struct {
	Path  string `json:"path"`
	Ports []int  `json:"ports"` // 平常會有一個。同一個資料夾開了兩次就有兩個，正在用的在前面。正在啟動時是空的
	State string `json:"state"` // running、starting、stopping
	Ours  bool   `json:"ours"`  // 從 DevDomain 啟動的，看得到 log
	Open  bool   `json:"open"`  // 開在所有位址，同一個網路的人也連得到
	Line  string `json:"line"`  // 啟動途中印出來的最新一行

	Waiting bool   `json:"waiting"` // 還沒執行，在準備或等別人
	Stuck   bool   `json:"stuck"`   // 在等的有啟動失敗的
	Group   string `json:"group"`   // 從哪個群組啟動的
	For     string `json:"for"`     // 在等誰，空白是在準備

	waits lang.Words
}

// Conflict 是接不了手的平常 port。
type Conflict struct {
	Port int    `json:"port"`
	By   string `json:"by"`
	PID  int    `json:"pid"` // 認不出是誰時是 0

	by *lang.Text
}

// Unknown 是認不出專案的 server。
type Unknown struct {
	PID     int    `json:"pid"`
	Port    int    `json:"port"`
	Command string `json:"command"`
	Hidden  bool   `json:"hidden"` // 看不到在哪個資料夾，通常是用系統管理員身分開的
}

// CopyName 把對外的名稱換成裡面用的。主資料夾對外叫 main，裡面是空白。
func CopyName(key string) string {
	if key == mainKey {
		return ""
	}
	return key
}

// CopyKey 把裡面用的名稱換成對外的，跟 CopyName 相反。
func CopyKey(copy string) string { return keyOf(copy) }

// Said 是換成某一種語言的。
func (s State) Said(c lang.Code) State {
	s.Projects = slices.Clone(s.Projects)
	for i := range s.Projects {
		p := &s.Projects[i]
		p.Folders, p.Copies, p.Conflicts, p.Failures = slices.Clone(p.Folders), slices.Clone(p.Copies), slices.Clone(p.Conflicts), slices.Clone(p.Failures)
		for j := range p.Folders {
			p.Folders[j].Title = CopyTitle(p.Folders[j].Key).In(c)
		}
		for j := range p.Copies {
			p.Copies[j].Title = CopyTitle(p.Copies[j].Key).In(c)
			p.Copies[j].Servers = slices.Clone(p.Copies[j].Servers)
			for k := range p.Copies[j].Servers {
				p.Copies[j].Servers[k].For = p.Copies[j].Servers[k].waits.In(c)
			}
		}
		for j := range p.Conflicts {
			p.Conflicts[j].By = p.Conflicts[j].by.In(c)
		}
		for j := range p.Failures {
			f := &p.Failures[j]
			f.Title = CopyTitle(f.Copy).In(c)
			if f.why != nil {
				f.Lines = strings.Split(lang.Say(c, f.why), "\n")
			}
		}
	}
	s.Groups = slices.Clone(s.Groups)
	for i := range s.Groups {
		list := slices.Clone(s.Groups[i].Containers)
		for j := range list {
			list[j].For, list[j].Wrong = list[j].waits.In(c), lang.Say(c, list[j].why)
		}
		s.Groups[i].Containers = list
	}
	s.Containers = slices.Clone(s.Containers)
	for i := range s.Containers {
		s.Containers[i].Note = s.Containers[i].note.In(c)
	}
	return s
}

// CopyTitle 是某一份顯示在畫面上的名稱。
func CopyTitle(key string) *lang.Text { return titleOf(CopyName(key)) }

func titleOf(copy string) *lang.Text {
	if copy == "" {
		return lang.T("主資料夾")
	}
	return lang.Raw(copy)
}

// onDisk 是從專案的資料夾看出來的事。
type onDisk struct {
	folders []Folder
	guesses map[string]string
	gone    bool
}

// lookAgain 是隔多久才重讀專案的資料夾。一個專案要讀好幾個檔案，畫面幾秒就問一次，但是分支和啟動指令很少變。
const lookAgain = 10 * time.Second

// look 讀每個專案的資料夾。要讀很多檔案，所以不能佔著鎖。
func (r *Registry) look() map[string]onDisk {
	r.mu.RLock()
	projects, now := slices.Clone(r.data.Projects), r.now()
	for i := range projects {
		projects[i].Servers = slices.Clone(projects[i].Servers)
	}
	r.mu.RUnlock()
	r.diskMu.Lock()
	defer r.diskMu.Unlock()
	recent := now.Sub(r.diskAt) < lookAgain
	if !recent {
		r.diskAt = now
	}
	out := map[string]onDisk{}
	for _, p := range projects {
		if d, ok := r.disk[p.ID]; ok && recent && !slices.ContainsFunc(p.Servers, func(s Server) bool { _, known := d.guesses[s.Path]; return !known }) {
			out[p.ID] = d
			continue
		}
		d := onDisk{folders: []Folder{}, guesses: map[string]string{}}
		copies := project.Copies(p.Folder)
		if _, err := os.Stat(p.Folder); len(copies) == 0 && errors.Is(err, fs.ErrNotExist) { // 只有 worktree 的專案，本來就沒有主資料夾
			d.gone = true
		}
		for _, c := range copies {
			d.folders = append(d.folders, Folder{keyOf(c.Copy), titleOf(c.Copy).String(), c.Branch})
		}
		for _, s := range p.Servers {
			d.guesses[s.Path] = ""
			if len(copies) > 0 {
				d.guesses[s.Path] = project.Command(filepath.Join(copies[0].Root, filepath.FromSlash(s.Path)), copies[0].Root)
			}
		}
		out[p.ID] = d
	}
	r.disk = out
	return out
}

func keyOf(copy string) string {
	if copy == "" {
		return mainKey
	}
	return copy
}

func (r *Registry) State() State {
	disk := r.look()
	r.mu.RLock()
	defer r.mu.RUnlock()
	held := slices.DeleteFunc(r.ports(), func(p Port) bool { return r.blocked[p.Number] })
	out := State{Settings: r.data.Settings, Projects: []ProjectState{}, Groups: r.groupStates(), Unknown: []Unknown{}, Containers: append([]Container{}, r.containers...), Notes: append([]Note{}, r.data.Notes...)}
	for _, x := range r.loose {
		if _, ok := r.assignmentOf(x); !ok {
			out.Unknown = append(out.Unknown, Unknown{x.Process.PID, x.Port, x.Process.Command, x.Process.Folder == ""})
		}
	}
	for _, p := range r.data.Projects {
		copy, chosen := r.current(p)
		p.Servers = slices.Clone(p.Servers)
		d := disk[p.ID]
		if d.guesses == nil { // 剛剛才出現的專案，下次就會有
			d = onDisk{folders: []Folder{}, guesses: map[string]string{}}
		}
		state := ProjectState{Project: p, Picked: chosen, Now: keyOf(copy), Copies: r.copies(p, held, d.folders), Conflicts: r.conflicts(p), Failures: r.failures(p), Folders: d.folders, Guesses: d.guesses, Gone: d.gone}
		if base := filepath.Base(p.Folder); project.Slug(base) != p.Name {
			state.Title = base
		}
		state.Missing = missing(state)
		out.Projects = append(out.Projects, state)
	}
	slices.SortStableFunc(out.Projects, func(a, b ProjectState) int { return rankActive(a) - rankActive(b) })
	return out
}

// missing 是目前使用的那一份還沒開的 server。分支沒開的會用主資料夾的，不算缺。
func missing(p ProjectState) []string {
	out := []string{}
	if p.Off || !slices.ContainsFunc(p.Folders, func(f Folder) bool { return f.Key == p.Now }) {
		return out
	}
	for _, s := range p.Servers {
		up := slices.ContainsFunc(p.Copies, func(c Copy) bool {
			return (c.Key == p.Now || c.Key == mainKey) && slices.ContainsFunc(c.Servers, func(x CopyServer) bool { return x.Path == s.Path })
		})
		if !up && !s.Skip && !s.Away {
			out = append(out, s.Path)
		}
	}
	return out
}

// rankActive 有在跑的排前面，改用別台主機的也算。
func rankActive(p ProjectState) int {
	if len(p.Copies) > 0 || slices.ContainsFunc(p.Servers, func(s Server) bool { return s.Away }) {
		return 0
	}
	return 1
}

func (r *Registry) copies(p Project, held []Port, folders []Folder) []Copy {
	all := r.of(p.ID)
	slices.SortFunc(all, byStart)
	out := []Copy{}
	add := func(copy, branch string) {
		if key := keyOf(copy); !slices.ContainsFunc(out, func(c Copy) bool { return c.Key == key }) {
			out = append(out, Copy{Key: key, Title: titleOf(copy).String(), Branch: branch, Domain: copyDomain(p, copy) + ".localhost", Servers: r.servers(p, copy, all, held)})
		}
	}
	for _, x := range all {
		add(x.Place.Copy, x.Place.Branch)
	}
	for _, j := range r.jobs {
		if j.Project == p.ID && !j.Failed {
			branch := ""
			if i := slices.IndexFunc(folders, func(f Folder) bool { return f.Key == keyOf(j.Copy) }); i >= 0 {
				branch = folders[i].Branch
			}
			add(j.Copy, branch)
		}
	}
	slices.SortStableFunc(out, func(a, b Copy) int { return rankMain(a) - rankMain(b) }) // 主資料夾排第一
	return out
}

func rankMain(c Copy) int {
	if c.Key == mainKey {
		return 0
	}
	return 1
}

// servers 列出某一份正在跑和正在啟動的 server。
func (r *Registry) servers(p Project, copy string, all []Running, held []Port) []CopyServer {
	out := []CopyServer{}
	for _, s := range p.Servers {
		one := CopyServer{Path: s.Path, Ports: []int{}}
		first, _ := r.pick(p, copy, s, false)
		for _, x := range all {
			if x.Place.Copy != copy || x.Place.Server != s.Path {
				continue
			}
			port := x.Port
			if x.Given && slices.ContainsFunc(held, func(h Port) bool { return h.wanted && h.from.Process == x.Process }) {
				port = s.Port // 臨時的 port 使用者不用知道，平常的 port 就打得開
			}
			if x.Process == first.Process {
				one.Ports = slices.Insert(one.Ports, 0, port)
			} else {
				one.Ports = append(one.Ports, port)
			}
			one.State, one.Ours = "running", one.Ours || x.Job != ""
			one.Open = one.Open || slices.ContainsFunc(x.Addrs, func(a netip.Addr) bool { return !a.IsLoopback() })
			if slices.ContainsFunc(r.jobs, func(j Job) bool { return j.ID == x.Job && j.Stopping }) {
				one.State = "stopping"
			}
		}
		if job, ok := r.job(p.ID, copy, s.Path); ok && one.State == "" {
			if slices.ContainsFunc(all, func(x Running) bool { return x.Job == job.ID }) {
				continue // 指令開起來的是這個專案的另一個 server
			}
			one.State, one.Ours, one.Waiting, one.Stuck, one.Group = "starting", true, job.Waiting, job.Stuck, job.Group
			one.waits = r.names(p.ID, job.For)
			one.For = one.waits.In(lang.Source)
			if job.Stopping {
				one.State = "stopping"
			}
		}
		if one.State != "" {
			out = append(out, one)
		}
	}
	return out
}

func (r *Registry) failures(p Project) []Failure {
	out := []Failure{}
	for _, j := range r.jobs {
		if j.Failed && j.Project == p.ID {
			out = append(out, Failure{j.ID, keyOf(j.Copy), titleOf(j.Copy).String(), j.Server, j.Ready, j.Code, j.Lines, j.Logged, fixFor(j.Why), j.Why})
		}
	}
	return out
}

func fixFor(why error) string {
	var told *reply.Error
	if errors.As(why, &told) {
		switch told.Code {
		case NoCommand:
			return "command"
		case NoPackages:
			return "install"
		}
	}
	return ""
}

func (r *Registry) conflicts(p Project) []Conflict {
	out := []Conflict{}
	for _, port := range r.ports() {
		if port.project != p.ID || !port.wanted || !r.blocked[port.Number] {
			continue
		}
		c := Conflict{Port: port.Number, by: cmp.Or(r.containerOn(port.Number), lang.T("其他程式"))}
		if r.Holder != nil {
			if by := r.Holder(port.Number); by != nil {
				c.by = by
			}
		}
		for _, x := range r.running() {
			if x.Port != port.Number {
				continue
			}
			c.by, c.PID = titleOf(x.Place.Copy), x.Process.PID
			if other, _, ok := r.owned(x); ok && other.ID != p.ID {
				c.by = lang.T("{project}的{copy}", other.Name, c.by)
			}
		}
		c.By = c.by.String()
		out = append(out, c)
	}
	return out
}

// PIDs 是某個專案的某一份正在跑的程式。copy 是 main 或空白時，是主資料夾。沒寫 servers 就是全部。
func (r *Registry) PIDs(id, copy string, servers []string) []int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	copy = CopyName(copy)
	var out []int
	for _, x := range r.of(id) {
		if x.Place.Copy == copy && (len(servers) == 0 || slices.Contains(servers, x.Place.Server)) && !slices.Contains(out, x.Process.PID) {
			out = append(out, x.Process.PID)
		}
	}
	return out
}

// Whose 是某個 PID 屬於哪個專案的哪個 server。認不出專案的 known 是 false。
func (r *Registry) Whose(pid int) (at Other, known bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, x := range r.running() {
		if x.Process.PID == pid {
			return Other{idOf(x.Place.Main), x.Place.Copy, x.Place.Server, x.Given}, true
		}
	}
	return Other{}, false
}

// Knows 看 PID 是不是列在畫面上的 server。只能停掉畫面上看得到的。
func (r *Registry) Knows(pid int) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	same := func(x Running) bool { return x.Process.PID == pid }
	return slices.ContainsFunc(r.seen, same) || slices.ContainsFunc(r.loose, same)
}
