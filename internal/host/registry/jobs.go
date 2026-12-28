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
	Title   string
	Folder  string // server 的資料夾
	Command string
	Env     string // 使用者自己填的環境變數
	Usual   int    // 平常的 port
	Log     string // log 放在哪裡，相對於放 log 的資料夾
}

// ServerTitle 是伺服器的稱呼。只有一個就叫伺服器，有好幾個時用資料夾名稱，一樣的寫完整的路徑。
func (p Project) ServerTitle(s Server) string {
	if len(p.Servers) < 2 {
		return "伺服器"
	}
	name := p.folderName(s)
	if slices.ContainsFunc(p.Servers, func(x Server) bool { return x.Path != s.Path && p.folderName(x) == name }) {
		return s.Path
	}
	return name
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

func (e Unlisted) Error() string { return Before(e.Name) + "還不在清單上" }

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
		return nil, fmt.Errorf("找不到 %s 的資料夾，可能移走或刪掉了", cmp.Or(copy, p.Name))
	}
	root := copies[i].Root
	var out []Start
	var skipped error
	var unknown []string
	for _, s := range wanted {
		folder := filepath.Join(root, filepath.FromSlash(s.Path))
		start := Start{Place: copies[i], Project: id, Title: p.ServerTitle(s), Folder: folder, Command: s.Command, Env: s.Env, Usual: s.Port, Log: logFolder(p, s.Path)}
		start.Server = s.Path
		if info, err := os.Stat(folder); err != nil || !info.IsDir() {
			skipped = errors.Join(skipped, fmt.Errorf("%s 裡沒有 %s 這個資料夾", root, s.Path))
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
		skipped = errors.Join(skipped, &reply.Error{Code: NoCommand, Project: id, Message: "不知道怎麼啟動" + After(strings.Join(unknown, "、"))})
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
		return p, nil, &reply.Error{Code: Paused, Project: id, Message: p.Name + " 暫停中"}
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
				return p, nil, fmt.Errorf("已經在跑了：%s", p.ServerTitle(s))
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
		return p, nil, fmt.Errorf("%s 都在跑了（%s）", p.Name, titleOf(copy))
	}
	return p, nil, &reply.Error{Code: NothingToStart, Project: id, Message: p.Name + " 沒有要一起啟動的伺服器"}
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

// After 是接在中文後面的名稱。英文和數字開頭的，前面要空一格。
func After(name string) string {
	if name != "" && name[0] < 0x80 {
		return " " + name
	}
	return name
}

// Usual 是不是某個專案平常的 port。這種 port 不能拿來當臨時的。
func (r *Registry) Usual(port int) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.ContainsFunc(r.data.Projects, func(p Project) bool {
		return slices.ContainsFunc(p.Servers, func(s Server) bool { return s.Port == port })
	})
}

// Locate 找出在 folder 執行的指令屬於哪個專案的哪個 server。
// as 是使用者指定的專案，寫法跟網域一樣：shop 或 api.shop。空白就看資料夾。
func (r *Registry) Locate(folder, as string) (project.Place, error) {
	place, found := project.Locate(folder)
	if as == "" {
		if !found {
			return place, errors.New("這個資料夾不在 git 專案裡，加上 --as <專案> 指定要接到哪一個")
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
			return place, fmt.Errorf("找不到「%s」，現在還沒有任何專案", name)
		}
		return place, fmt.Errorf("找不到「%s」。目前有：%s", name, strings.Join(names, "、"))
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
			return place, fmt.Errorf("%s 沒有「%s」這個伺服器", p.Name, label)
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
	return "", fmt.Errorf("找不到%s的資料夾，可能移走或刪掉了", Before(After(titleOf(copy))))
}

var onDrive = regexp.MustCompile(`^[A-Za-z]:[\\/]`)

// Find 找出一個資料夾屬於清單上的哪個專案、哪一份。
func (r *Registry) Find(folder string) (id, copy string, err error) {
	folder = project.Native(folder)
	if !OnThisComputer(folder) {
		return "", "", errors.New("資料夾要寫這台電腦上的完整路徑")
	}
	place, found := project.Locate(folder)
	if !found {
		return "", "", fmt.Errorf("%s 不在 git 專案裡", folder)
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

// Before 是放在中文前面的名稱。英文和數字結尾的，後面要空一格。
func Before(name string) string {
	if name != "" && name[len(name)-1] < 0x80 {
		return name + " "
	}
	return name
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

// remote 檢查別台主機的網址，回傳給使用者看的說明。
func (s Server) remoteProblem() string {
	if s.Remote == "" {
		if s.Away {
			return "還沒填網址"
		}
		return ""
	}
	u, err := url.Parse(s.Remote)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "要以 http:// 或 https:// 開頭，例如 https://test.example.com"
	}
	host, port := hostPort(u.Host)
	switch {
	case u.User != nil:
		return "網址裡不能有帳號密碼"
	case u.RawQuery != "" || u.Fragment != "":
		return "只能填到路徑，後面不能有 ? 或 #"
	case strings.HasSuffix(host, ".localhost"):
		return "要填真正的位址，不能填 .localhost 的網域"
	case isLocal(host) && port == s.Port:
		return "這是它自己平常的 port，會轉回自己"
	}
	return ""
}

func (s Server) remote() Target {
	u, err := url.Parse(s.Remote)
	if err != nil {
		return Target{} // 存進來時檢查過了
	}
	return Target{Remote: u, AnyCert: s.AnyCert}
}
