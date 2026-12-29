package registry

import (
	"cmp"
	"errors"
	"fmt"
	"hash/fnv"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/host/project"
	"devdomain/internal/reply"
	"devdomain/lang"
)

// Job 是從 DevDomain 啟動的 server。失敗的會留著，直到再啟動一次或使用者關掉。
type Job struct {
	ID                    string
	Project, Copy, Server string
	Stopping              bool
	Failed                bool
	Ready                 bool // 曾經打得開
	Logged                bool // 有 log 可以看。還沒開始就失敗的沒有
	Code                  int
	Lines                 []string
	Why                   error // 還沒開始就知道會失敗的原因
}

// SetJobs 換成最新的狀態。
func (r *Registry) SetJobs(jobs []Job) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.jobs = jobs
}

// job 找出某一份的某個 server 是不是從 DevDomain 啟動的。server 是空白時，那一份的任何一個都算。
func (r *Registry) job(id, copy, server string) (Job, bool) {
	i := slices.IndexFunc(r.jobs, func(j Job) bool {
		return !j.Failed && j.Project == id && j.Copy == copy && (server == "" || j.Server == server)
	})
	if i < 0 {
		return Job{}, false
	}
	return r.jobs[i], true
}

// up 是某一份有沒有在跑，正在啟動的也算。
func (r *Registry) up(id, copy string) bool {
	_, starting := r.job(id, copy, "")
	return starting || r.alive(id, copy)
}

// Start 是啟動一個 server 需要知道的事。
type Start struct {
	project.Place
	Project string
	Title   *lang.Text
	Folder  string // server 的資料夾
	Command string
	Env     string // 使用者自己填的環境變數
	Usual   int    // 平常的 port
	Log     string // log 放在哪裡，相對於放 log 的資料夾
}

// Glance 是一個專案現在的樣子，給事件比對前後用。不讀專案的資料夾，每秒都可以問。
type Glance struct {
	ID, Name string
	Off      bool
	Now      string // 目前使用哪一份，主資料夾是 main
	Choice   string // 使用者選了哪一份，停掉一陣子才會忘記。沒有選是空白
	Up       bool   // 有沒有在跑的
	Kept     bool   // 已經記住了，不是剛出現的
	Others   []Other
}

// Other 是一個不是從 DevDomain 啟動的 server。重開之後 PID 會變，還是同一個。
type Other struct {
	Project, Copy, Server string
	Given                 bool // 用 devdomain run 開的
}

// Glance 另外回傳 server 要跑多久才算數，和剛開起來時要多久才會全部認出來。
func (r *Registry) Glance() (list []Glance, enough, settle time.Duration) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, p := range r.data.Projects {
		copy, _ := r.current(p)
		g := Glance{ID: p.ID, Name: p.Name, Off: p.Off, Now: keyOf(copy)}
		if c, ok := r.picked[p.ID]; ok {
			g.Choice = keyOf(c.copy)
		}
		g.Kept = slices.ContainsFunc(p.Servers, func(s Server) bool { _, fresh := r.fresh[freshKey{p.ID, s.Path}]; return !fresh })
		for _, x := range r.of(p.ID) {
			g.Up = true
			if x.Job == "" {
				g.Others = append(g.Others, Other{p.ID, x.Place.Copy, x.Place.Server, x.Given})
			}
		}
		list = append(list, g)
	}
	// 三個都檢查過了，讀得進來就不會錯
	enough, _ = config.ParseDuration(r.data.Settings.RememberAfter)
	ask, _ := config.ParseDuration(r.data.Settings.AskAfter)
	check, _ := config.ParseDuration(r.data.Settings.CheckEvery)
	return list, enough, ask + 2*check
}

// Call 是怎麼稱呼一個 server，例如「shop 的 web（fix-cart）」。專案只有一個 server 時用專案的名稱。
func (r *Registry) Call(id, copy, server string) *lang.Text {
	r.mu.RLock()
	defer r.mu.RUnlock()
	name := lang.Raw(server)
	if i := r.index(id); i >= 0 {
		p := r.data.Projects[i]
		name = lang.Raw(p.Name)
		if j := p.server(server); j >= 0 && len(p.Servers) > 1 {
			name = lang.T("{name}的{server}", p.Name, p.ServerTitle(p.Servers[j]))
		}
	}
	if copy = CopyName(copy); copy != "" {
		return lang.T("{what}（{why}）", name, copy)
	}
	return name
}

// ServerTitle 是伺服器的稱呼。只有一個就叫伺服器，有好幾個時用資料夾名稱，一樣的寫完整的路徑。
func (p Project) ServerTitle(s Server) *lang.Text {
	if len(p.Servers) < 2 {
		return lang.T("伺服器")
	}
	name := p.folderName(s)
	if slices.ContainsFunc(p.Servers, func(x Server) bool { return x.Path != s.Path && p.folderName(x) == name }) {
		return lang.Raw(s.Path)
	}
	return lang.Raw(name)
}

func (p Project) folderName(s Server) string {
	folder := s.Path
	if folder == "." {
		folder = p.Folder
	}
	// 指令在 container 裡執行時，看到的是 Windows 的路徑，不能用 filepath.Base
	return folder[strings.LastIndexAny(folder, `/\`)+1:]
}

// 不能啟動、但是到專案的設定改了就會好的原因。
const (
	NoCommand      = "no-command"       // 從專案的檔案猜不出怎麼啟動，使用者也沒有填
	NothingToStart = "nothing-to-start" // 每個 server 都設成不要一起啟動
	Paused         = "paused"           // 使用者暫停了這個專案
)

// Unlisted 是 DevDomain 還沒看過的專案。
type Unlisted struct{ Name string }

func (e Unlisted) Error() string         { return e.In(lang.Source) }
func (e Unlisted) In(c lang.Code) string { return lang.T("{name}還不在清單上", e.Name).In(c) }

// Plan 決定要啟動哪些 server。沒有指定就是這一份還沒開的，不含使用者說不要一起啟動的。
func (r *Registry) Plan(id, copy string, servers []string) ([]Start, error) {
	copy = CopyName(copy)
	p, wanted, err := r.wanted(id, copy, servers)
	if err != nil {
		return nil, err
	}
	// 下面要讀檔案，不能佔著鎖
	copies := project.Copies(p.Folder)
	i := slices.IndexFunc(copies, func(c project.Place) bool { return c.Copy == copy })
	if i < 0 {
		return nil, lang.T("找不到{name}的資料夾，可能移走或刪掉了", cmp.Or(copy, p.Name))
	}
	root := copies[i].Root
	var out []Start
	var skipped error
	var unknown lang.Words
	for _, s := range wanted {
		folder := filepath.Join(root, filepath.FromSlash(s.Path))
		start := Start{Place: copies[i], Project: id, Title: p.ServerTitle(s), Folder: folder, Command: s.Command, Env: s.Env, Usual: s.Port, Log: logFolder(p, s.Path)}
		start.Server = s.Path
		if info, err := os.Stat(folder); err != nil || !info.IsDir() {
			skipped = errors.Join(skipped, lang.T("{root}裡沒有{path}這個資料夾", root, s.Path))
			continue
		}
		if start.Command == "" {
			start.Command = project.Command(folder, root)
		}
		if start.Command == "" {
			unknown = append(unknown, start.Title)
			continue
		}
		out = append(out, start)
	}
	if len(unknown) > 0 {
		skipped = errors.Join(skipped, reply.New(NoCommand, id, lang.T("不知道怎麼啟動{servers}", unknown)))
	}
	if len(out) == 0 || (skipped != nil && len(servers) > 0) {
		return nil, skipped
	}
	return out, nil
}

func (r *Registry) wanted(id, copy string, servers []string) (Project, []Server, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	i := r.index(id)
	if i < 0 {
		return Project{}, nil, errGone
	}
	p := r.data.Projects[i]
	p.Servers = slices.Clone(p.Servers)
	if p.Off {
		return p, nil, reply.New(Paused, id, lang.T("{name}暫停中", p.Name))
	}
	var out []Server
	running := false
	for _, s := range p.Servers {
		asked := slices.Contains(servers, s.Path)
		if len(servers) > 0 && !asked {
			continue
		}
		_, starting := r.job(id, copy, s.Path)
		if starting || slices.ContainsFunc(r.of(id), func(x Running) bool { return x.Place.Copy == copy && x.Place.Server == s.Path }) {
			if asked {
				return p, nil, lang.T("已經在跑了：{server}", p.ServerTitle(s))
			}
			running = true
			continue
		}
		if asked || (!s.Skip && !s.Away) {
			out = append(out, s)
		}
	}
	switch {
	case len(out) > 0:
		return p, out, nil
	case running:
		return p, nil, lang.T("{name}都在跑了（{copy}）", p.Name, titleOf(copy))
	}
	return p, nil, reply.New(NothingToStart, id, lang.T("{name}沒有要一起啟動的伺服器", p.Name))
}

// Together 是啟動這個專案時，還要一起啟動哪些。對方也有設定的話，一路算下去。
func (r *Registry) Together(id string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	all := []string{id}
	for i := 0; i < len(all); i++ {
		if at := r.index(all[i]); at >= 0 {
			for _, next := range r.data.Projects[at].With {
				if !slices.Contains(all, next) {
					all = append(all, next)
				}
			}
		}
	}
	return all[1:]
}

// Usual 是不是某個專案平常的 port。這種 port 不能拿來當臨時的。
func (r *Registry) Usual(port int) bool { return r.UsualOf(port) != "" }

// UsualOf 是哪個專案平常用這個 port，沒有是空白。
func (r *Registry) UsualOf(port int) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, p := range r.data.Projects {
		if slices.ContainsFunc(p.Servers, func(s Server) bool { return s.Port == port }) {
			return p.Name
		}
	}
	return ""
}

// Locate 找出在 folder 執行的指令屬於哪個專案的哪個 server。
// as 是使用者指定的專案，寫法跟網域一樣：shop 或 api.shop。空白就看資料夾。
func (r *Registry) Locate(folder, as string) (project.Place, error) {
	place, found := project.Locate(folder)
	if as == "" {
		if !found {
			return place, lang.T("這個資料夾不在 git 專案裡，加上 --as <專案> 指定要接到哪一個")
		}
		return place, nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	label, name, ok := strings.Cut(as, ".")
	if !ok {
		label, name = "", as
	}
	i := slices.IndexFunc(r.data.Projects, func(p Project) bool { return p.Name == name })
	if i < 0 {
		var names []string
		for _, p := range r.data.Projects {
			names = append(names, p.Name)
		}
		if len(names) == 0 {
			return place, lang.T("找不到「{name}」，現在還沒有任何專案", name)
		}
		return place, lang.T("找不到「{name}」。目前有：{names}", name, lang.Join(names))
	}
	p := r.data.Projects[i]
	if !found || idOf(place.Main) != p.ID { // 例如另外 clone 的一份，當成這個專案的另一份
		if !found {
			place = project.Place{Root: folder}
		}
		place.Main, place.Copy = p.Folder, project.Slug(filepath.Base(place.Root))
	}
	if ok || p.server(place.Server) < 0 {
		j := slices.IndexFunc(p.Servers, func(s Server) bool { return s.Label == label })
		if j < 0 {
			return place, lang.T("{name}沒有「{label}」這個伺服器", p.Name, label)
		}
		place.Server = p.Servers[j].Path
	}
	return place, nil
}

// Folder 是專案某一份的資料夾。
func (r *Registry) Folder(id, copy string) (string, error) {
	r.mu.RLock()
	i := r.index(id)
	if i < 0 {
		r.mu.RUnlock()
		return "", errGone
	}
	main := r.data.Projects[i].Folder
	r.mu.RUnlock()
	copy = CopyName(copy)
	copies := project.Copies(main) // 要讀檔案，不能佔著鎖
	if j := slices.IndexFunc(copies, func(c project.Place) bool { return c.Copy == copy }); j >= 0 {
		return copies[j].Root, nil
	}
	return "", lang.T("找不到{copy}的資料夾，可能移走或刪掉了", titleOf(copy))
}

var onDrive = regexp.MustCompile(`^[A-Za-z]:[\\/]`)

// Find 找出一個資料夾屬於清單上的哪個專案、哪一份。
func (r *Registry) Find(folder string) (id, copy string, err error) {
	folder = project.Native(folder)
	if !OnThisComputer(folder) {
		return "", "", lang.T("資料夾要寫這台電腦上的完整路徑")
	}
	place, found := project.Locate(folder)
	if !found {
		return "", "", lang.T("{folder}不在 git 專案裡", folder)
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if id = idOf(place.Main); r.index(id) < 0 {
		return "", "", Unlisted{filepath.Base(place.Main)}
	}
	return id, keyOf(place.Copy), nil
}

// Describe 是某個位置的 server 平常的 port 和打開它的網域。還沒看過的 server，port 是 0。
func (r *Registry) Describe(place project.Place) (usual int, address string) {
	look := project.Inspect(filepath.Join(place.Root, filepath.FromSlash(place.Server)))
	hasFront := project.HasFront(place.Main)
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, copy := Project{Name: project.Slug(filepath.Base(place.Main))}, ""
	if i := r.index(idOf(place.Main)); i >= 0 {
		p = r.data.Projects[i]
		copy, _ = r.current(p)
	}
	name := p.Name
	if copy != place.Copy {
		name = copyDomain(p, place.Copy)
	}
	if j := p.server(place.Server); j >= 0 {
		return p.Servers[j].Port, domain(p.Servers[j].Label, name)
	}
	return 0, domain(label(p, Running{Place: place, Look: look}, hasFront), name)
}

// logFolder 用看得懂的名稱，加上編號避免撞名。
func logFolder(p Project, server string) string {
	sum := fnv.New32a()
	sum.Write([]byte(server))
	return filepath.Join(logsOf(p), fmt.Sprintf("%s-%08x", project.Slug(server), sum.Sum32()))
}

func logsOf(p Project) string { return project.Slug(filepath.Base(p.Folder)) + "-" + p.ID }

// Logs 是某個 server 的 log 放在哪裡，相對於放 log 的資料夾。server 是空白時，是整個專案的。
func (r *Registry) Logs(id, server string) (string, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	i := r.index(id)
	if i < 0 {
		return "", errGone
	}
	if server == "" {
		return logsOf(r.data.Projects[i]), nil
	}
	if r.data.Projects[i].server(server) < 0 {
		return "", errNoServer
	}
	return logFolder(r.data.Projects[i], server), nil
}

// Limits 是停止時最多等多久、log 保留幾次、每次最多幾個 byte。
func (r *Registry) Limits() (wait time.Duration, runs int, size int64) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s := r.data.Settings.filled()
	wait, _ = config.ParseDuration(s.StopWait) // 存進來時檢查過了
	size, _ = config.ParseSize(s.LogSize)
	return wait, s.LogRuns, size
}

// remoteProblem 檢查別台主機的網址，回傳給使用者看的說明。沒問題是 nil。
func (s Server) remoteProblem() *lang.Text {
	if s.Remote == "" {
		if s.Away {
			return lang.T("還沒填網址")
		}
		return nil
	}
	u, err := url.Parse(s.Remote)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return lang.T("要以 http:// 或 https:// 開頭，例如 https://test.example.com")
	}
	host, port := hostPort(u.Host)
	switch {
	case u.User != nil:
		return lang.T("網址裡不能有帳號密碼")
	case u.RawQuery != "" || u.Fragment != "":
		return lang.T("只能填到路徑，後面不能有 ? 或 #")
	case strings.HasSuffix(host, ".localhost"):
		return lang.T("要填真正的位址，不能填 .localhost 的網域")
	case isLocal(host) && port == s.Port:
		return lang.T("這是它自己平常的 port，會轉回自己")
	}
	return nil
}

func (s Server) remote() Target {
	u, err := url.Parse(s.Remote)
	if err != nil {
		return Target{} // 存進來時檢查過了
	}
	return Target{Remote: u, AnyCert: s.AnyCert}
}
