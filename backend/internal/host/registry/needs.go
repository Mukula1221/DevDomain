package registry

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"devdomain/internal/host/wsl"
	"devdomain/lang"
)

// Need 是要用到的 container，或整個 compose 專案。
type Need struct {
	Engine  string `json:"engine"`  // docker 或 podman，在 WSL 裡的看 wsl 套件
	Name    string `json:"name"`    // 空白是整個 compose 檔
	File    string `json:"file"`    // compose 檔的完整位置，不是用 compose 開的是空白
	Project string `json:"project"` // compose 的專案名稱，空白由 compose 決定
	Service string `json:"service"` // compose 檔裡的名稱
}

// Title 是畫面上的稱呼。
func (n Need) Title() string {
	if n.Name != "" {
		return n.Name
	}
	if n.Project != "" { // compose 專案
		return n.Project
	}
	return n.File[strings.LastIndexAny(n.File, `/\`)+1:] // 指令在 container 裡執行時，看到的是 Windows 的路徑
}

// Ref 把一項寫成一個字串，排隊時用來認是哪一個。FromRef 換回來。
func (n Need) Ref() string {
	return strings.Join([]string{n.Engine, n.Name, n.File, n.Project, n.Service}, "\n")
}

func FromRef(ref string) (n Need) {
	f := append(strings.Split(ref, "\n"), make([]string, 5)...)
	return Need{f[0], f[1], f[2], f[3], f[4]}
}

// Key 是在「Containers」頁怎麼找到這一項。整個 compose 的後面多一條斜線，裡面可能有同名的 container。
func (n Need) Key() string {
	if n.Name == "" {
		return n.Engine + "-" + n.Title() + "/"
	}
	return n.Engine + "-" + n.Name
}

// Crate 是 docker 或 podman 裡的一個 container，停掉的也算。
type Crate struct {
	ID      string `json:"-"`
	Engine  string `json:"engine"`
	Name    string `json:"name"`
	Image   string `json:"image"`
	State   string `json:"state"` // running、starting、unhealthy、stopped
	Exit    string `json:"-"`     // 停掉的才有，結束代碼。還沒啟動過的是空白
	Just    bool   `json:"-"`     // 剛剛才結束
	Ports   []int  `json:"ports"`
	Web     int    `json:"web"` // 最像網站的那一個 port，沒有是 0
	File    string `json:"file"`
	Project string `json:"project"`
	Service string `json:"service"`
	Own     bool   `json:"own"` // DevDomain 自己，不能操作
	Up      int64  `json:"up"`  // 執行了幾秒，docker 只說大概的。沒在執行是 0
}

// Done 是跑完就結束的，例如建立資料表。有對外的 port 就不是，資料庫用 docker stop 停掉時結束代碼也是 0。
func (c Crate) Done() bool { return c.State == "stopped" && c.Exit == "0" && len(c.Ports) == 0 }

// NeedState 是一項 container 現在怎樣。
type NeedState struct {
	Need
	Title string `json:"title"`
	Image string `json:"image"`
	State string `json:"state"` // 跟 Crate 一樣，missing 是還沒建立或已經刪掉，空白是還不知道
	Count int    `json:"count"` // 整個 compose 檔時有幾個
	Ports []int  `json:"ports"`
	Note  string `json:"note"` // 使用者寫的說明
}

const Gone = "missing"

var containerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

func (n Need) problem() *lang.Text {
	_, distro := wsl.Split(n.Engine)
	compose := func(file string) bool {
		ext := strings.ToLower(filepath.Ext(file))
		return (filepath.IsAbs(file) || (distro != "" && strings.HasPrefix(file, "/"))) && (ext == ".yaml" || ext == ".yml")
	}
	switch {
	case !wsl.Valid(n.Engine):
		return lang.T("必須是 docker 或 podman 的 container")
	case n.Name == "" && n.File == "", n.Name != "" && !containerName.MatchString(n.Name):
		return lang.T("container 名稱錯誤")
	case n.File != "" && slices.ContainsFunc(strings.Split(n.File, ","), func(f string) bool { return !compose(f) }):
		return lang.T("{file}不是 compose 檔", n.File)
	case (n.Project != "" && !containerName.MatchString(n.Project)) || (n.Service != "" && !containerName.MatchString(n.Service)):
		return lang.T("container 名稱錯誤")
	}
	return nil
}

// SetCrates 更新現在有哪些 container。known 是問得到的，沒有列出來的才能說是不見了。
// asleep 是在關著的 WSL 裡的，一定沒有在跑。
func (r *Registry) SetCrates(list []Crate, known, asleep []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.crates, r.engines, r.asleep = list, known, asleep
}

// Crates 是現在有哪些 container，engines 是哪些指令問得到。
func (r *Registry) Crates() (list []Crate, engines []string) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.crates), slices.Clone(r.engines)
}

// Needed 是群組裡的 container 在哪些指令裡。
func (r *Registry) Needed() (engines []string) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, g := range r.data.Groups {
		for _, x := range g.Containers {
			if !slices.Contains(engines, x.Engine) {
				engines = append(engines, x.Engine)
			}
		}
	}
	return engines
}

// Stored 找出設定裡寫的同一項。拿去執行的要用存起來的這一份，不能用對方給的。
func (r *Registry) Stored(n Need) (Need, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, g := range r.data.Groups {
		if i := slices.IndexFunc(g.Containers, func(x Supply) bool { return n.same(x.Need) }); i >= 0 {
			return g.Containers[i].Need, true
		}
	}
	if s, ok := r.stackOf(n); ok {
		return r.NeedOf(s), true
	}
	return Need{}, false
}

// same 是不是同一項。整個 compose 檔時比檔案，專案名稱可能沒有寫。
func (n Need) same(x Need) bool {
	return n.Engine == x.Engine && n.Name == x.Name && (n.Name != "" || (samePath(n.Engine, n.File, x.File) && (n.Project == "" || x.Project == "" || n.Project == x.Project)))
}

// samePath 只比第一個檔案。有沒有一起讀 override 檔，都是同一個 compose 專案。
func samePath(engine, a, b string) bool {
	a, _, _ = strings.Cut(a, ",")
	b, _, _ = strings.Cut(b, ",")
	if _, distro := wsl.Split(engine); distro != "" {
		a, b = wsl.Path(a), wsl.Path(b)
	}
	slash := strings.NewReplacer(`\`, "/")
	return strings.EqualFold(slash.Replace(a), slash.Replace(b)) // 只用來比對，Linux 上剛好只差大小寫的很少見
}

// CratesOf 是某一項裡面有哪些 container。
func (r *Registry) CratesOf(n Need) []Crate {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.cratesOf(n)
}

func (r *Registry) cratesOf(n Need) (out []Crate) {
	for _, c := range r.crates {
		if c.Engine == n.Engine && (c.Name == n.Name || (n.Name == "" && samePath(n.Engine, c.File, n.File) && (n.Project == "" || n.Project == c.Project))) {
			out = append(out, c)
		}
	}
	return out
}

// StateOf 把一項裡面全部的 container 合起來說。
func (r *Registry) StateOf(n Need) NeedState {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.needState(n)
}

func (r *Registry) needState(n Need) NeedState {
	out := NeedState{Need: n, Title: n.Title(), Ports: []int{}, Note: r.note(n)}
	list := r.cratesOf(n)
	out.Count = len(list)
	for _, c := range list {
		out.Ports = append(out.Ports, c.Ports...)
	}
	if len(list) == 0 {
		switch {
		case slices.Contains(r.asleep, n.Engine):
			out.State = "stopped"
		case slices.Contains(r.engines, n.Engine):
			out.State = Gone
		}
		return out
	}
	out.Image = list[0].Image
	if on := slices.DeleteFunc(slices.Clone(list), Crate.Done); slices.ContainsFunc(on, func(c Crate) bool { return c.State != "stopped" }) {
		list = on
	}
	for _, state := range []string{"stopped", "unhealthy", "starting", "running"} { // 有一個還沒好就不算好
		if slices.ContainsFunc(list, func(c Crate) bool { return c.State == state }) {
			out.State = state
			return out
		}
	}
	return out
}
