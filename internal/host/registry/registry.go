// Package registry 記住有哪些專案，決定每個網址現在接到哪一份。
package registry

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/fsutil"
	"devdomain/internal/host/project"
	"devdomain/internal/host/scan"
	"devdomain/internal/host/sdk"
	"devdomain/lang"
)

const (
	schema = 1
	// mainKey 是主資料夾對外的名稱，用在網址和指令：shop-main.localhost。
	mainKey = "main"
	// reserved 是管理畫面自己的網域。
	reserved = "devdomain"

	askAfterMax = 10 * time.Minute
	wakeWaitMax = 5 * time.Minute
)

// Server 是專案裡一個會開 port 的程式。
type Server struct {
	Path  string `json:"path"`  // 在專案裡的資料夾
	Label string `json:"label"` // 網址前面那一段，空白代表直接用專案的網域
	Front bool   `json:"front"`
	Port  int    `json:"port"` // 平常的 port
	Sure  bool   `json:"sure"` // port 是檔案裡寫的或使用者填的，不是猜的

	Command string `json:"command"` // 啟動指令，空白代表自動判斷
	Env     string `json:"env"`     // 啟動時另外加的環境變數，一行一個
	Skip    bool   `json:"skip"`    // 啟動專案時不要一起啟動，例如後端都用 Visual Studio 開

	Remote  string `json:"remote"`  // 別台主機的網址
	Away    bool   `json:"away"`    // 現在改用別台主機
	AnyCert bool   `json:"anyCert"` // 不檢查別台主機的憑證
}

// Project 是記住的專案。只記不會變的事，分支和正在跑的 server 都是當場查的。
type Project struct {
	ID       string   `json:"id"`
	Folder   string   `json:"folder"`
	Name     string   `json:"name"` // 網域名稱，不含 .localhost
	Note     string   `json:"note"` // 使用者寫的說明
	Redirect bool     `json:"redirect"`
	Off      bool     `json:"off"`
	Group    string   `json:"group"`   // 啟動時要一起啟動的群組，空白是只啟動自己
	With     []string `json:"with"`    // 0.26.1 以前的「一起啟動的專案」，只有換回舊版時用得到
	Wake     bool     `json:"wake"`    // 打開網址時自動啟動
	Idle     string   `json:"idle"`    // 多久沒有人用就停掉，空白是不停
	Console  bool     `json:"console"` // 把瀏覽器的錯誤寫進 log
	Badge    bool     `json:"badge"`   // 網頁角落標示分支
	Install  bool     `json:"install"` // 啟動前缺少套件就先安裝
	Files    string   `json:"files"`   // 要複製到新分支的檔案，寫法跟 .gitignore 一樣，一行一個
	Servers  []Server `json:"servers"`
}

func (p Project) server(path string) int {
	return slices.IndexFunc(p.Servers, func(s Server) bool { return s.Path == path })
}

// domain 是某個 server 的網域，不含 .localhost。
func (p Project) domain(s Server) string { return strings.TrimPrefix(s.Label+"."+p.Name, ".") }

// Main 是用專案網域的那個 server，通常是前端。
func (p Project) Main() Server {
	if i := slices.IndexFunc(p.Servers, func(s Server) bool { return s.Label == "" }); i >= 0 {
		return p.Servers[i]
	}
	if len(p.Servers) > 0 {
		return p.Servers[0]
	}
	return Server{}
}

type Settings struct {
	CheckEvery string `json:"checkEvery"` // 多久檢查一次
	KeepChoice string `json:"keepChoice"` // 選的那一份停掉多久之後，換回主資料夾
	// AskAfter 是新看到的 port 要開多久，才去問是不是網站。
	AskAfter string `json:"askAfter"`
	// RememberAfter 是第一次看到的 server 要跑多久才記住。跑測試時短暫開的不用留在清單上。
	RememberAfter string `json:"rememberAfter"`

	WakeWait string `json:"wakeWait"` // 打開網址自動啟動時，網頁裡的程式抓資料最多等多久

	Reopen    bool   `json:"reopen"`    // 打開 DevDomain 時恢復上次執行中的伺服器
	Login     bool   `json:"login"`     // 登入 Windows 時打開 DevDomain。以登錄檔為準，檔案裡的不算
	StartWait string `json:"startWait"` // 照順序啟動時，最多等前一步多久
	CopySize  string `json:"copySize"`  // 準備新的分支時，一次最多複製多大

	StopWait string `json:"stopWait"` // 停止時最多等多久，再來就強制關掉
	LogRuns  int    `json:"logRuns"`  // 每個 server 的 log 保留幾次
	LogSize  string `json:"logSize"`  // 每次最多多大

	EventSize string `json:"eventSize"` // 事件的檔案最大
	EventKeep int    `json:"eventKeep"` // 事件的舊檔案保留幾份

	Containers     bool   `json:"containers"`     // container 也自動有網域
	ContainerEvery string `json:"containerEvery"` // 多久看一次
	ContainerKeep  string `json:"containerKeep"`  // 停掉的在清單上留多久
	ContainerWait  string `json:"containerWait"`  // docker 或 podman 多久沒有回答就放棄

	BuildWait  string `json:"buildWait"`  // 建置和下載 image 最多等多久
	LookDepth  int    `json:"lookDepth"`  // 找 compose 檔和 Dockerfile 時往下看幾層
	SearchFrom int    `json:"searchFrom"` // 要選的專案超過幾個，畫面上才有搜尋
}

func DefaultSettings() Settings {
	return Settings{CheckEvery: "1s", KeepChoice: "30s", AskAfter: "3s", RememberAfter: "10s", WakeWait: "30s", StartWait: "2m", CopySize: "100MB", StopWait: "10s", LogRuns: 5, LogSize: "5MB", EventSize: "1MB", EventKeep: 3, ContainerEvery: "10s", ContainerKeep: "10m", ContainerWait: "10s", BuildWait: "30m", LookDepth: 2, SearchFrom: 8}
}

// filled 把沒填的補上預設值。
func (s Settings) filled() Settings {
	d := DefaultSettings()
	s.AskAfter, s.WakeWait = cmp.Or(s.AskAfter, d.AskAfter), cmp.Or(s.WakeWait, d.WakeWait)
	s.StartWait, s.CopySize = cmp.Or(s.StartWait, d.StartWait), cmp.Or(s.CopySize, d.CopySize)
	s.StopWait, s.LogRuns, s.LogSize = cmp.Or(s.StopWait, d.StopWait), cmp.Or(s.LogRuns, d.LogRuns), cmp.Or(s.LogSize, d.LogSize)
	s.EventSize, s.EventKeep = cmp.Or(s.EventSize, d.EventSize), cmp.Or(s.EventKeep, d.EventKeep)
	s.ContainerEvery, s.ContainerKeep, s.ContainerWait = cmp.Or(s.ContainerEvery, d.ContainerEvery), cmp.Or(s.ContainerKeep, d.ContainerKeep), cmp.Or(s.ContainerWait, d.ContainerWait)
	s.BuildWait, s.LookDepth, s.SearchFrom = cmp.Or(s.BuildWait, d.BuildWait), cmp.Or(s.LookDepth, d.LookDepth), cmp.Or(s.SearchFrom, d.SearchFrom)
	return s
}

func eventSize(s string) (int64, bool) {
	n, err := config.ParseSize(s)
	return n, err == nil && n >= 10_000 && n <= 100_000_000
}

func copySize(s string) (int64, bool) {
	n, err := config.ParseSize(s)
	return n, err == nil && n >= 1_000_000 && n <= 10_000_000_000
}

func startWait(s string) (time.Duration, bool) {
	d, err := config.ParseDuration(s)
	return d, err == nil && d >= 10*time.Second && d <= 30*time.Minute
}

func eventKeep(n int) bool { return n >= 1 && n <= 100 }

// limit 是一段時間可以填多少。
type limit struct {
	field    string
	value    *string
	usual    string
	min, max time.Duration
	message  *lang.Text
}

// count 是一個數字可以填多少。
type count struct {
	field    string
	value    *int
	usual    int
	min, max int
	message  *lang.Text
}

func containerTimes(s *Settings) []limit {
	d := DefaultSettings()
	return []limit{
		{"containerEvery", &s.ContainerEvery, d.ContainerEvery, 2 * time.Second, 10 * time.Minute, lang.T("必須介於 2s 到 10m，例如 10s")},
		{"containerKeep", &s.ContainerKeep, d.ContainerKeep, 0, 24 * time.Hour, lang.T("最多 24h，例如 10m")},
		{"containerWait", &s.ContainerWait, d.ContainerWait, time.Second, time.Minute, lang.T("必須介於 1s 到 1m，例如 10s")},
		{"buildWait", &s.BuildWait, d.BuildWait, time.Minute, 24 * time.Hour, lang.T("必須介於 1m 到 24h，例如 30m")},
	}
}

// containerCounts 是只能填數字的。
func containerCounts(s *Settings) []count {
	d := DefaultSettings()
	return []count{
		{"lookDepth", &s.LookDepth, d.LookDepth, 1, 10, lang.T("必須介於 1 到 10")},
		{"searchFrom", &s.SearchFrom, d.SearchFrom, 1, 1000, lang.T("必須介於 1 到 1000")},
	}
}

type saved struct {
	Schema   int       `json:"schema"`
	Settings Settings  `json:"settings"`
	Groups   []Group   `json:"groups"` // 0.26.1 以前的檔案沒有這一項
	Projects []Project `json:"projects"`
	Stacks   []Stack   `json:"stacks,omitempty"` // 從 compose 檔和 Dockerfile 建立的 container
	Notes    []Note    `json:"notes,omitempty"`  // container 的說明
}

// Running 是一個正在跑的 server。
type Running struct {
	Process scan.Process
	Place   project.Place
	Look    project.Look
	Addrs   []netip.Addr
	Port    int
	TLS     bool
	Job     string // 從 DevDomain 啟動的編號，自己開的是空白
	Given   bool   // port 是 DevDomain 給的臨時 port，不是平常的
}

type choice struct {
	copy string
	seen time.Time // 最後一次看到這一份還在跑
}

type assignment struct {
	started int64
	project string
	server  string
	copy    string // 是哪一份。使用者只說是哪個專案時不知道，用 port 分辨
}

type Registry struct {
	// Holder 是 DevDomain 自己還有誰拿著某個 port，例如轉送。沒有就是 nil
	Holder func(port int) *lang.Text

	file   string
	trial  bool // 只是用來檢查的複本，不會存
	shares bool // 別的程式開在所有位址時，還能不能再開 127.0.0.1 的同一個 port。只有 Windows 可以
	now    func() time.Time

	diskMu sync.Mutex
	disk   map[string]onDisk // 上次讀專案資料夾的結果，用專案的編號找
	diskAt time.Time

	mu       sync.RWMutex
	data     saved
	seen     []Running // 認得出專案的
	loose    []Running // 認不出專案的
	jobs     []Job     // 從 DevDomain 啟動的，照啟動的順序
	assigned map[int]assignment
	picked   map[string]choice
	opened   map[string]bool // 啟動過、還沒停止的群組
	blocked  map[int]bool
	links    map[string]link        // 自己新增的網域 → 接到哪個專案
	fresh    map[freshKey]time.Time // 剛出現、還沒跑夠久的 server
	written  []byte                 // 上次寫進檔案的內容

	containers []Container
	crates     []Crate
	engines    []string // 哪些指令問得到
	asleep     []string // 在關著的 WSL 裡的指令
}

type freshKey struct{ project, server string }

func Open(file string) (*Registry, error) {
	r := &Registry{
		file: file, shares: runtime.GOOS == "windows", now: time.Now,
		data:     saved{Schema: schema, Settings: DefaultSettings(), Groups: []Group{}, Projects: []Project{}},
		assigned: map[int]assignment{}, picked: map[string]choice{}, opened: map[string]bool{}, blocked: map[int]bool{}, links: map[string]link{}, fresh: map[freshKey]time.Time{},
	}
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return nil, lang.T("無法讀取專案設定：{why}", err)
	}
	data := r.data
	data.Groups = nil // 分得出是舊的檔案，還是本來就沒有群組
	if err := json.Unmarshal(b, &data); err != nil {
		// 專案會自己重新出現，不用讓使用者卡在這裡。原本的檔案留著，還救得回來
		if err := os.WriteFile(file+".broken", b, 0o600); err != nil {
			return nil, lang.T("專案設定已損毀，且無法備份：{why}", err)
		}
		return r, nil
	}
	// 只能手動改檔案，寫錯時換回預設值。不然「設定」頁會一直存不進去，又看不出是哪裡錯
	if d, err := config.ParseDuration(data.Settings.AskAfter); err != nil || d > askAfterMax {
		data.Settings.AskAfter = DefaultSettings().AskAfter
	}
	if d, err := config.ParseDuration(data.Settings.WakeWait); err != nil || d > wakeWaitMax {
		data.Settings.WakeWait = DefaultSettings().WakeWait
	}
	if _, ok := startWait(data.Settings.StartWait); !ok {
		data.Settings.StartWait = DefaultSettings().StartWait
	}
	if _, ok := copySize(data.Settings.CopySize); !ok {
		data.Settings.CopySize = DefaultSettings().CopySize
	}
	if _, ok := eventSize(data.Settings.EventSize); !ok {
		data.Settings.EventSize = DefaultSettings().EventSize
	}
	if !eventKeep(data.Settings.EventKeep) {
		data.Settings.EventKeep = DefaultSettings().EventKeep
	}
	for _, x := range containerTimes(&data.Settings) {
		if d, err := config.ParseDuration(*x.value); err != nil || d < x.min || d > x.max {
			*x.value = x.usual
		}
	}
	for _, x := range containerCounts(&data.Settings) {
		if *x.value < x.min || *x.value > x.max {
			*x.value = x.usual
		}
	}
	r.data, r.written = data, b
	if r.data.Groups == nil {
		r.fromWith()
	}
	return r, nil
}

// save 把該記住的寫回檔案，沒有改變就不寫。呼叫前要先拿到鎖。
func (r *Registry) save() error {
	if r.trial {
		return nil
	}
	keep := r.data
	keep.Projects = []Project{}
	for _, p := range r.data.Projects {
		p.Servers = slices.DeleteFunc(slices.Clone(p.Servers), func(s Server) bool {
			_, fresh := r.fresh[freshKey{p.ID, s.Path}]
			return fresh
		})
		if len(p.Servers) > 0 {
			keep.Projects = append(keep.Projects, p)
		}
	}
	b, err := json.MarshalIndent(keep, "", "  ")
	if err != nil || bytes.Equal(b, r.written) {
		return err
	}
	if err := fsutil.WriteFile(r.file, b, 0o600); err != nil {
		return lang.T("無法儲存專案設定：{why}", err)
	}
	r.written = b
	return nil
}

func idOf(folder string) string {
	if runtime.GOOS == "windows" {
		folder = strings.ToLower(folder)
	}
	sum := sha256.Sum256([]byte(filepath.ToSlash(folder)))
	return hex.EncodeToString(sum[:4])
}

func (r *Registry) index(id string) int {
	return slices.IndexFunc(r.data.Projects, func(p Project) bool { return p.ID == id })
}

// Set 換成最新一次查到的結果。沒看過的專案和 server 會自動記住。
func (r *Registry) Set(running, unknown []Running) error {
	fronts := r.lookForFronts(running)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen, r.loose = running, unknown
	for _, x := range running {
		r.learn(x, fronts[x.Place.Main])
	}
	r.settle()
	now := r.now()
	keep, _ := config.ParseDuration(r.data.Settings.KeepChoice) // 存進來時檢查過了
	for id, c := range r.picked {
		switch {
		case r.up(id, c.copy):
			r.picked[id] = choice{c.copy, now}
		case now.Sub(c.seen) >= keep:
			delete(r.picked, id)
		}
	}
	return r.save()
}

// settle 決定剛出現的 server 要不要記住：跑得夠久就記住，太快停掉就當作沒出現過。
func (r *Registry) settle() {
	enough, _ := config.ParseDuration(r.data.Settings.RememberAfter) // 存進來時檢查過了
	for key, since := range r.fresh {
		alive := slices.ContainsFunc(r.seen, func(x Running) bool { return idOf(x.Place.Main) == key.project && x.Place.Server == key.server })
		if long := r.now().Sub(since) >= enough; alive && !long {
			continue
		} else if !long {
			i := r.index(key.project)
			p := &r.data.Projects[i]
			if p.Servers = slices.DeleteFunc(p.Servers, func(s Server) bool { return s.Path == key.server }); len(p.Servers) == 0 {
				r.data.Projects = slices.Delete(r.data.Projects, i, i+1)
			}
		}
		delete(r.fresh, key)
	}
}

// lookForFronts 找出新專案裡有沒有前端。要讀很多資料夾，所以在拿到鎖之前先做。
func (r *Registry) lookForFronts(running []Running) map[string]bool {
	r.mu.RLock()
	var mains []string
	for _, x := range running {
		i := r.index(idOf(x.Place.Main))
		if (i < 0 || r.data.Projects[i].server(x.Place.Server) < 0) && !slices.Contains(mains, x.Place.Main) {
			mains = append(mains, x.Place.Main)
		}
	}
	r.mu.RUnlock()
	out := map[string]bool{}
	for _, main := range mains {
		out[main] = project.HasFront(main)
	}
	return out
}

// common 是開發工具預設用的 port。
var common = map[int]bool{1234: true, 3000: true, 4000: true, 4200: true, 4321: true, 5000: true, 5173: true, 6006: true, 8000: true, 8080: true, 8081: true, 8888: true, 9000: true}

// Lists 看這個 server 是不是已經在清單上。
func (r *Registry) Lists(at project.Place) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	i := r.index(idOf(at.Main))
	return i >= 0 && r.data.Projects[i].server(at.Server) >= 0
}

// learn 加入沒看過的專案和 server。
func (r *Registry) learn(x Running, hasFront bool) {
	id := idOf(x.Place.Main)
	i := r.index(id)
	if i < 0 {
		name := project.Slug(filepath.Base(x.Place.Main))
		r.data.Projects = append(r.data.Projects, Project{ID: id, Folder: x.Place.Main, Name: r.unused(name), Servers: []Server{}})
		i = len(r.data.Projects) - 1
	}
	p := &r.data.Projects[i]
	if j := p.server(x.Place.Server); j >= 0 {
		s := &p.Servers[j]
		// 第一次看到的可能是臨時開的，例如為了避開衝突換過的 port
		if !s.Sure && x.Place.Copy == "" && !common[s.Port] && common[x.Port] {
			s.Port = x.Port
		}
		return
	}
	port, sure := x.Look.Port, true
	if port == 0 {
		port, sure = x.Port, false
		if x.Given {
			port = project.DefaultPort(filepath.Join(x.Place.Root, filepath.FromSlash(x.Place.Server)))
		}
	}
	p.Servers = append(p.Servers, Server{Path: x.Place.Server, Label: label(*p, x, hasFront), Front: x.Look.Front, Port: port, Sure: sure})
	// 誰先被發現不一定，固定前端在最前面，畫面才不會每次不一樣
	slices.SortFunc(p.Servers, func(a, b Server) int {
		if a.Front != b.Front {
			if a.Front {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Path, b.Path)
	})
	if !x.Given { // 用 devdomain run 開的是使用者自己要的，馬上記住
		r.fresh[freshKey{id, x.Place.Server}] = r.now()
	}
}

// label 決定網址前面要不要多一段。網頁直接用專案的網域，專案裡沒有網頁時給第一個看到的 server。
func label(p Project, x Running, hasFront bool) string {
	labels, others := []string{}, []string{}
	for _, s := range p.Servers {
		labels, others = append(labels, s.Label), append(others, s.Path)
	}
	if !slices.Contains(labels, "") && (x.Look.Front || !hasFront) {
		return ""
	}
	return numbered(project.Label(x.Place.Server, filepath.Base(x.Place.Main), others), func(name string) bool { return slices.Contains(labels, name) })
}

func (r *Registry) unused(name string) string {
	return numbered(name, func(name string) bool {
		return name == reserved || slices.ContainsFunc(r.data.Projects, func(p Project) bool { return p.Name == name })
	})
}

// numbered 名稱被用掉時，後面加上 -2、-3。
func numbered(name string, taken func(string) bool) string {
	for n, out := 2, name; ; n++ {
		if !taken(out) {
			return out
		}
		out = name + "-" + strconv.Itoa(n)
	}
}

// SetBlocked 記住哪些平常的 port 接不了手，畫面要說明是誰佔住。
func (r *Registry) SetBlocked(ports map[int]bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.blocked = ports
}

var (
	errGone     = lang.T("找不到這個專案，可能已移除")
	errNoServer = lang.T("這個專案沒有這個伺服器")
)

// Use 切換到某一份。copy 是 worktree 的名稱，main 或空白是主資料夾。
func (r *Registry) Use(id, copy string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.index(id) < 0 {
		return errGone
	}
	copy = CopyName(copy)
	if !r.up(id, copy) {
		return lang.T("{copy}未執行，請先啟動伺服器", titleOf(copy))
	}
	r.picked[id] = choice{copy, r.now()}
	return nil
}

var (
	nameRE  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,28}[a-z0-9])?$`)
	badName = lang.T("網域僅能使用英文、數字和 -，最多 30 個字")
)

// cleanEnv 是使用者填的環境變數，換行統一成一種。
func cleanEnv(text string) string { return strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n")) }

// cleanLines 是一行一個的清單，拿掉空白的行。Windows 的 \ 換成 /，才跟 .gitignore 的寫法一樣。
func cleanLines(text string) string {
	var out []string
	for line := range strings.Lines(text) {
		if line = strings.ReplaceAll(strings.TrimSpace(line), `\`, "/"); line != "" && !slices.Contains(out, line) {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// domainName 使用者可能連 .localhost 一起打。
func domainName(text string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(text)), ".localhost")
}

// nameProblem 說明這個專案為什麼不能用這個網域，可以用就是 nil。
func (r *Registry) nameProblem(id, name string) *lang.Text {
	switch {
	case !nameRE.MatchString(name):
		return badName
	case name == reserved:
		return lang.T("{domain}是 DevDomain 保留的網域，請使用其他名稱", reserved+".localhost")
	}
	for _, other := range r.data.Projects {
		if other.ID != id && other.Name == name {
			return lang.T("{name}.localhost 已由{folder}使用", name, other.Folder)
		}
	}
	return nil
}

// Save 修改專案的設定。資料夾、server 的位置和類型不能改，以記住的為準。
func (r *Registry) Save(next Project) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.index(next.ID)
	if i < 0 {
		return errGone
	}
	p := r.data.Projects[i]
	p.Servers = slices.Clone(p.Servers)
	p.Name, p.Note = domainName(next.Name), config.CleanNote(next.Note)
	p.Redirect, p.Off = next.Redirect, next.Off
	p.Wake, p.Idle, p.Console, p.Badge = next.Wake, strings.TrimSpace(next.Idle), next.Console, next.Badge
	p.Install, p.Files, p.Group = next.Install, cleanLines(next.Files), ""
	if at := r.group(next.Group); at >= 0 && r.data.Groups[at].has(p.ID) {
		p.Group = next.Group
	}

	var ps config.Problems
	report := func(field string, message *lang.Text) {
		ps = append(ps, config.NewProblem(p.ID, field, message))
	}
	if message := r.nameProblem(p.ID, p.Name); message != nil {
		report("name", message)
	}
	if message := config.NoteProblem(p.Note); message != nil {
		report("note", message)
	}
	if message := idleProblem(p.Idle); message != nil {
		report("idle", message)
	}
	if slices.ContainsFunc(strings.Split(p.Files, "\n"), func(line string) bool { return slices.Contains(strings.Split(line, "/"), "..") }) {
		report("files", lang.T("僅能指定專案裡的檔案"))
	}
	used := map[string]bool{}
	for j := range p.Servers {
		s := &p.Servers[j]
		if k := next.server(s.Path); k >= 0 {
			s.Sure = s.Sure || s.Port != next.Servers[k].Port
			n := next.Servers[k]
			s.Label, s.Port = strings.ToLower(strings.TrimSpace(n.Label)), n.Port
			s.Command, s.Env, s.Skip = strings.TrimSpace(n.Command), cleanEnv(n.Env), n.Skip
			s.Remote, s.Away, s.AnyCert = strings.TrimSpace(n.Remote), n.Away, n.AnyCert
		}
		at := fmt.Sprintf("servers[%d].", j)
		switch {
		case used[s.Label] && s.Label == "":
			report(at+"label", lang.T("僅能有一個留空"))
		case used[s.Label]:
			report(at+"label", lang.T("其他伺服器已使用「{label}」", s.Label))
		case s.Label != "" && !nameRE.MatchString(s.Label):
			report(at+"label", badName)
		}
		used[s.Label] = true
		if s.Port < 1 || s.Port > 65535 {
			report(at+"port", lang.T("port 必須介於 1 到 65535"))
		}
		if err := sdk.Check(s.Env); err != nil {
			report(at+"env", lang.Wrap(err))
		}
		if message := s.remoteProblem(); message != nil {
			report(at+"remote", message)
		}
	}
	if len(ps) > 0 {
		return ps
	}
	r.data.Projects[i] = p
	for _, s := range p.Servers {
		delete(r.fresh, freshKey{p.ID, s.Path}) // 使用者改過的一定要記住
	}
	return r.save()
}

// Forget 從清單移除專案。有寫 servers 就只移除那幾個，一個都不剩時專案也一起移除。之後又開了 server，會用預設值重新出現。
func (r *Registry) Forget(id string, servers ...string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.index(id)
	if i < 0 {
		return errGone
	}
	p := &r.data.Projects[i]
	for _, path := range servers {
		if p.server(path) < 0 {
			return errNoServer
		}
	}
	gone := func(s Server) bool { return len(servers) == 0 || slices.Contains(servers, s.Path) }
	for _, s := range p.Servers {
		if gone(s) {
			delete(r.fresh, freshKey{id, s.Path})
		}
	}
	if p.Servers = slices.DeleteFunc(slices.Clone(p.Servers), gone); len(p.Servers) > 0 {
		return r.save()
	}
	r.data.Projects = slices.Delete(r.data.Projects, i, i+1)
	for j, p := range r.data.Projects {
		r.data.Projects[j].With = slices.DeleteFunc(slices.Clone(p.With), func(x string) bool { return x == id })
	}
	r.leaveGroups(id)
	delete(r.picked, id)
	return r.save()
}

func (r *Registry) SaveSettings(s Settings) error {
	s = s.filled()
	var ps config.Problems
	for _, x := range []struct {
		field, value string
		min, max     time.Duration
		message      *lang.Text
	}{
		{"checkEvery", s.CheckEvery, 200 * time.Millisecond, time.Minute, lang.T("必須介於 200ms 到 1m，例如 1s")},
		{"keepChoice", s.KeepChoice, 0, time.Hour, lang.T("最多 1h，例如 30s")},
		{"askAfter", s.AskAfter, 0, askAfterMax, lang.T("最多 10m，例如 3s")},
		{"rememberAfter", s.RememberAfter, 0, 10 * time.Minute, lang.T("最多 10m，例如 10s")},
		{"wakeWait", s.WakeWait, 0, wakeWaitMax, lang.T("最多 5m，例如 30s")},
		{"stopWait", s.StopWait, 0, 5 * time.Minute, lang.T("最多 5m，例如 10s")},
	} {
		if d, err := config.ParseDuration(x.value); err != nil || d < x.min || d > x.max {
			ps = append(ps, config.NewProblem("", "host."+x.field, x.message))
		}
	}
	if _, ok := startWait(s.StartWait); !ok {
		ps = append(ps, config.NewProblem("", "host.startWait", lang.T("必須介於 10s 到 30m，例如 2m")))
	}
	if _, ok := copySize(s.CopySize); !ok {
		ps = append(ps, config.NewProblem("", "host.copySize", lang.T("必須介於 1MB 到 10GB，例如 100MB")))
	}
	if s.LogRuns < 1 || s.LogRuns > 100 {
		ps = append(ps, config.NewProblem("", "host.logRuns", lang.T("必須介於 1 到 100")))
	}
	if n, err := config.ParseSize(s.LogSize); err != nil || n < 100_000 || n > 1_000_000_000 {
		ps = append(ps, config.NewProblem("", "host.logSize", lang.T("必須介於 100KB 到 1GB，例如 5MB")))
	}
	if _, ok := eventSize(s.EventSize); !ok {
		ps = append(ps, config.NewProblem("", "host.eventSize", lang.T("大小必須介於 10KB 到 100MB，例如 1MB")))
	}
	if !eventKeep(s.EventKeep) {
		ps = append(ps, config.NewProblem("", "host.eventKeep", lang.T("必須介於 1 到 100")))
	}
	for _, x := range containerTimes(&s) {
		if d, err := config.ParseDuration(*x.value); err != nil || d < x.min || d > x.max {
			ps = append(ps, config.NewProblem("", "host."+x.field, x.message))
		}
	}
	for _, x := range containerCounts(&s) {
		if *x.value < x.min || *x.value > x.max {
			ps = append(ps, config.NewProblem("", "host."+x.field, x.message))
		}
	}
	if len(ps) > 0 {
		return ps
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.data.Settings = s
	return r.save()
}

// EventLimits 是事件的檔案最大幾個 byte、舊的留幾份。
func (r *Registry) EventLimits() (size int64, keep int) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	size, _ = eventSize(r.data.Settings.EventSize) // 讀進來和存進來時都檢查過了
	return size, r.data.Settings.EventKeep
}

// CheckEvery 是多久檢查一次。
func (r *Registry) CheckEvery() time.Duration {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, err := config.ParseDuration(r.data.Settings.CheckEvery)
	if err != nil || d <= 0 {
		return time.Second
	}
	return d
}

// StartWait 是照順序啟動時最多等前一步多久，said 是使用者填的寫法。
func (r *Registry) StartWait() (limit time.Duration, said string) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	said = r.data.Settings.StartWait
	limit, _ = startWait(said) // 讀進來和存進來時都檢查過了
	return limit, said
}

// Reopens 是打開 DevDomain 時要不要恢復上次執行中的伺服器。
func (r *Registry) Reopens() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.data.Settings.Reopen
}

// CopySize 是準備新的分支時，一次最多複製幾個 byte。
func (r *Registry) CopySize() int64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	n, _ := copySize(r.data.Settings.CopySize) // 讀進來和存進來時都檢查過了
	return n
}

// AskAfter 是新看到的 port 要開多久，才去問是不是網站。
func (r *Registry) AskAfter() time.Duration {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, _ := config.ParseDuration(r.data.Settings.AskAfter) // 讀進來和存進來時都檢查過了
	return d
}

// Assign 把認不出專案的 server 指定給某個專案。程式結束就忘記。
func (r *Registry) Assign(pid int, id, server string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.index(id)
	if i < 0 {
		return errGone
	}
	if r.data.Projects[i].server(server) < 0 {
		return errNoServer
	}
	for _, x := range r.loose {
		if x.Process.PID == pid {
			r.assigned[pid] = assignment{x.Process.Started, id, server, strconv.Itoa(x.Port)}
			return nil
		}
	}
	return lang.T("這個伺服器已經停了")
}

// running 是目前全部算得上某個專案的 server，包含使用者自己指定的。
func (r *Registry) running() []Running {
	out := slices.Clone(r.seen)
	for _, x := range r.loose {
		if a, ok := r.assignmentOf(x); ok {
			x.Place = project.Place{Main: r.data.Projects[r.index(a.project)].Folder, Copy: a.copy, Server: a.server}
			out = append(out, x)
		}
	}
	return out
}

func (r *Registry) assignmentOf(x Running) (assignment, bool) {
	a, ok := r.assigned[x.Process.PID]
	return a, ok && a.started == x.Process.Started && r.index(a.project) >= 0
}

// owned 找出一個正在跑的 server 屬於哪個專案。使用者剛移除專案時會找不到。
func (r *Registry) owned(x Running) (Project, Server, bool) {
	i := r.index(idOf(x.Place.Main))
	if i < 0 {
		return Project{}, Server{}, false
	}
	p := r.data.Projects[i]
	j := p.server(x.Place.Server)
	if j < 0 {
		return Project{}, Server{}, false
	}
	return p, p.Servers[j], true
}

func (r *Registry) of(id string) []Running {
	return slices.DeleteFunc(r.running(), func(x Running) bool { return idOf(x.Place.Main) != id })
}

func (r *Registry) alive(id, copy string) bool {
	return slices.ContainsFunc(r.of(id), func(x Running) bool { return x.Place.Copy == copy })
}
