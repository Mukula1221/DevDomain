package registry

import (
	"cmp"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/host/project"
	"devdomain/internal/host/sdk"
	"devdomain/lang"
)

// maxInside 是最多列出幾個可以啟動的資料夾。
const maxInside = 12

// Addition 是使用者要加進清單的 server。
type Addition struct {
	Folder  string
	Command string // 空白就用猜的
	Env     string // 環境變數，空白就不改
	Name    string // 新專案的網域，空白就用資料夾名稱。已經在清單上的專案不會改
	Port    int    // 平常的 port，0 就看檔案裡寫的
}

// Proposal 是加進清單之前，從資料夾看出來的事。
type Proposal struct {
	Project string   `json:"project"` // 已經在清單上的專案編號，空白就是新的專案
	Name    string   `json:"name"`    // 專案的網域，不含 .localhost
	Server  string   `json:"server"`  // server 在專案裡的資料夾
	Domain  string   `json:"domain"`  // 這個 server 會用的網域，不含 .localhost
	Known   bool     `json:"known"`   // 這個 server 已經在清單上
	Command string   `json:"command"` // 啟動指令，猜不出來是空白
	Inside  []string `json:"inside"`  // 猜不出來時，裡面可以啟動的資料夾
}

// Added 是剛加進清單的 server。
type Added struct {
	Project string `json:"project"`
	Server  string `json:"server"`
	Copy    string `json:"copy"`   // 選的資料夾是哪一份的
	Domain  string `json:"domain"` // 不含 .localhost
	New     bool   `json:"new"`    // 專案也是新的
}

func problem(field string, message *lang.Text) error {
	return config.Problems{config.NewProblem("", field, message)}
}

// OnThisComputer 只收這台電腦的磁碟機上的完整路徑。打開網路上的資料夾時，Windows 會把登入資訊送給那台主機。
func OnThisComputer(folder string) bool {
	return filepath.IsAbs(folder) && (filepath.Separator != '\\' || onDrive.MatchString(folder))
}

// read 從使用者給的資料夾，看出是哪個專案的哪個 server、怎麼啟動。
func read(folder string) (x Running, command string, err error) {
	folder = strings.Trim(strings.TrimSpace(folder), `"`) // 檔案總管的「複製路徑」會加引號
	if folder == "" {
		return x, "", problem("folder", lang.T("尚未填寫資料夾"))
	}
	if folder = project.Native(folder); !OnThisComputer(folder) {
		example := "/home/me/shop"
		if runtime.GOOS == "windows" {
			example = `C:\work\shop`
		}
		return x, "", problem("folder", lang.T("請填寫這台電腦上的完整路徑，例如{example}", example))
	}
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return x, "", problem("folder", lang.T("找不到這個資料夾"))
	}
	place, ok := project.Locate(folder)
	if !ok {
		return x, "", problem("folder", lang.T("這個資料夾不在 git 專案中"))
	}
	folder = filepath.Join(place.Root, filepath.FromSlash(place.Server))
	return Running{Place: place, Look: project.Inspect(folder), Given: true}, project.Command(folder, place.Root), nil
}

// Inspect 說明一個資料夾加進清單之後會怎樣。只看，不會改。
func (r *Registry) Inspect(folder string) (Proposal, error) {
	x, guess, err := read(folder)
	if err != nil {
		return Proposal{}, err
	}
	hasFront := project.HasFront(x.Place.Main)
	trial := &Registry{now: r.now, fresh: map[freshKey]time.Time{}}
	r.mu.RLock()
	for _, p := range r.data.Projects {
		p.Servers = slices.Clone(p.Servers)
		trial.data.Projects = append(trial.data.Projects, p)
	}
	r.mu.RUnlock()

	out := Proposal{Server: x.Place.Server, Inside: []string{}}
	if id := idOf(x.Place.Main); trial.index(id) >= 0 {
		out.Project = id
	} else {
		hasFront = false // 第一個直接用專案的網域，跟 Add 一樣
	}
	_, _, out.Known = trial.owned(x)
	trial.learn(x, hasFront)
	p, s, _ := trial.owned(x)
	out.Name, out.Domain, out.Command = p.Name, p.domain(s), cmp.Or(s.Command, guess)
	if out.Command == "" {
		all := project.Servers(filepath.Join(x.Place.Root, filepath.FromSlash(x.Place.Server)))
		out.Inside = all[:min(len(all), maxInside)]
	}
	return out, nil
}

// Add 把使用者指定的資料夾加進清單。已經在清單上的 server 只改啟動指令。
func (r *Registry) Add(n Addition) (Added, error) {
	x, guess, err := read(n.Folder)
	if err != nil {
		return Added{}, err
	}
	command := strings.TrimSpace(n.Command)
	if command == "" && guess == "" {
		return Added{}, problem("command", lang.T("無法判斷啟動方式，請手動填寫"))
	}
	if err := sdk.Check(n.Env); err != nil {
		return Added{}, problem("env", lang.Wrap(err))
	}
	hasFront := project.HasFront(x.Place.Main)

	r.mu.Lock()
	defer r.mu.Unlock()
	id, name := idOf(x.Place.Main), domainName(n.Name)
	fresh := r.index(id) < 0
	if !fresh {
		name = ""
	} else {
		hasFront = false // 使用者填的網域就是這一個要用的，不能等之後的網頁來用
	}
	if name != "" {
		if message := r.nameProblem(id, name); message != nil {
			return Added{}, problem("name", message)
		}
	}
	r.learn(x, hasFront)
	p := &r.data.Projects[r.index(id)]
	p.Name = cmp.Or(name, p.Name)
	s := &p.Servers[p.server(x.Place.Server)]
	if n.Port > 0 && (!s.Sure || s.Port == x.Look.Port) { // 使用者自己改過的不動
		s.Port, s.Sure = n.Port, true
	}
	switch command {
	case "":
	case guess:
		s.Command = "" // 猜得到的不用記，專案改了才會跟著變
	default:
		s.Command = command
	}
	s.Env = cmp.Or(cleanEnv(n.Env), s.Env)
	delete(r.fresh, freshKey{id, s.Path}) // 使用者自己加的一定要記住
	for _, y := range r.loose {
		if n.Port > 0 && y.Port == n.Port { // 還開著的先算這個專案的，網域才不會突然打不開
			r.assigned[y.Process.PID] = assignment{y.Process.Started, id, s.Path, x.Place.Copy}
		}
	}
	return Added{id, s.Path, keyOf(x.Place.Copy), p.domain(*s), fresh}, r.save()
}
