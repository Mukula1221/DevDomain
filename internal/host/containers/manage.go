package containers

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"devdomain/internal/host/runner"
	"devdomain/internal/host/wsl"
	"devdomain/lang"
)

// container 現在怎樣。
const (
	Running   = "running"
	Starting  = "starting" // 在跑，健康檢查還沒通過
	Unhealthy = "unhealthy"
	Stopped   = "stopped"
)

// Status 是一個 container，停掉的也算。
type Status struct {
	ID, Engine, Name, Image string
	State                   string
	Exit                    string // 停掉的才有，結束代碼。還沒啟動過的是空白
	Just                    bool   // 不到一分鐘之前才結束
	Up                      int64  // 執行了幾秒，沒在執行是 0
	Ports                   []int  // 對外開的，停掉的是啟動之後會開的
	Web                     int    // 裡面最像網站的那一個，資料庫這類不算。沒有是 0
	Project, Service, File  string // 用 compose 開的才有，File 是 compose 檔的位置
}

const allFormat = `[{{json .ID}},{{json .Names}},{{json .Image}},{{json .State}},{{json .Status}},{{json .Ports}}` +
	`,{{json (.Label "com.docker.compose.project")}},{{json (.Label "com.docker.compose.service")}},{{json (.Label "com.docker.compose.project.config_files")}}` +
	`,{{json (.Label "org.testcontainers")}},{{json (.Label "com.docker.compose.oneoff")}}]`

// All 列出全部的 container，停掉的也算。
func All(ctx context.Context, program string) ([]Status, error) {
	out, err := call(ctx, program, "ps", "-a", "--no-trunc", "--format", allFormat)
	if err != nil {
		return nil, err
	}
	list, err := parseAll(program, out)
	if err != nil {
		return nil, err
	}
	// docker 不會列出停掉的 container 的 port，podman 會
	var asleep []string
	for _, c := range list {
		if c.State == Stopped && len(c.Ports) == 0 {
			asleep = append(asleep, c.ID)
		}
	}
	if len(asleep) == 0 {
		return list, nil
	}
	out, err = call(ctx, program, append([]string{"inspect", "--format", `{"id":{{json .Id}},"ports":{{json .HostConfig.PortBindings}}}`}, asleep...)...)
	if err != nil { // 剛好有一個被刪掉就會失敗，少了 port 還是看得到
		return list, nil
	}
	ports, err := bound(out)
	if err != nil {
		return nil, err
	}
	for i, c := range list {
		list[i].open(ports[c.ID])
	}
	return list, nil
}

// open 記下有哪些 port，照裡面的從小到大。
func (s *Status) open(list []Port) {
	for _, p := range list {
		s.Ports = append(s.Ports, p.Outside)
		if s.Web == 0 && !slices.Contains(notWeb, p.Inside) {
			s.Web = p.Outside
		}
	}
}

func parseAll(program, text string) ([]Status, error) {
	var out []Status
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		var f [11]string
		if err := json.Unmarshal([]byte(line), &f); err != nil {
			return nil, err
		}
		name, _, _ := strings.Cut(f[1], ",")
		if f[9] != "" || strings.EqualFold(f[10], "true") || (f[2] == "" && strings.HasSuffix(name, "-infra")) {
			continue
		}
		c := Status{ID: f[0], Engine: program, Name: name, Image: f[2], State: stateOf(f[3], f[4]), Ports: []int{}, Project: f[6], Service: f[7], File: f[8]}
		if c.State == Stopped {
			c.Exit, c.Just = ended(f[4])
		} else {
			c.Up = lasted(f[4])
		}
		c.open(ports(f[5]))
		out = append(out, c)
	}
	return out, nil
}

// stateOf 看懂狀態。有沒有通過健康檢查寫在 status 後面的括號裡。
func stateOf(state, status string) string {
	switch {
	case strings.EqualFold(state, "restarting"): // 當掉之後 docker 正在重新啟動
		return Starting
	case !strings.EqualFold(state, "running"):
		return Stopped
	case strings.Contains(status, "(health: starting)"), strings.Contains(status, "(starting)"): // docker 和 podman 的寫法不一樣
		return Starting
	case strings.Contains(status, "(unhealthy)"):
		return Unhealthy
	}
	return Running
}

var exited = regexp.MustCompile(`^Exited \((\d+)\)`)

// ended 看懂停掉的 status，例如 Exited (1) 3 seconds ago。
func ended(status string) (code string, just bool) {
	m := exited.FindStringSubmatch(status)
	if m == nil {
		return "", false
	}
	return m[1], strings.Contains(status, "second")
}

var lasting = regexp.MustCompile("(?i)^Up (?:About )?(an?|[0-9]+) (second|minute|hour|day|week|month|year)s?")

// lasted 看懂執行了多久，例如 Up About an hour。只有大概的數字，docker 和 podman 都不會說更細的。
func lasted(status string) int64 {
	m := lasting.FindStringSubmatch(status)
	if m == nil {
		return 1 // 不到一秒，或看不懂
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		n = 1
	}
	const day = 24 * 60 * 60
	return n * map[string]int64{"second": 1, "minute": 60, "hour": 60 * 60, "day": day, "week": 7 * day, "month": 30 * day, "year": 365 * day}[strings.ToLower(m[2])]
}

func bound(text string) (map[string][]Port, error) {
	out := map[string][]Port{}
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		var x struct {
			ID    string
			Ports map[string][]struct{ HostPort string }
		}
		if err := json.Unmarshal([]byte(line), &x); err != nil {
			return nil, err
		}
		var list []Port
		for name, hosts := range x.Ports {
			number, tcp := strings.CutSuffix(name, "/tcp")
			inside, err := strconv.Atoi(number)
			if !tcp || err != nil {
				continue
			}
			for _, h := range hosts {
				if n, err := strconv.Atoi(h.HostPort); err == nil && n > 0 && !slices.ContainsFunc(list, func(p Port) bool { return p.Outside == n }) {
					list = append(list, Port{Inside: inside, Outside: n})
				}
			}
		}
		slices.SortFunc(list, func(a, b Port) int { return a.Inside - b.Inside })
		out[x.ID] = list
	}
	return out, nil
}

// Actions 是可以對一個 container 做的事。刪除另外處理，看 Remove。
var Actions = []string{"start", "stop", "restart"}

// Do 啟動、停止或重新啟動。好幾個一次交給 docker，停止時才不用一個一個等。
func Do(ctx context.Context, program, action string, names ...string) error {
	_, err := call(ctx, program, append([]string{action}, names...)...)
	return err
}

// Names 是 compose 會自己找的檔名，前面的優先。
var Names = []string{"compose.yaml", "compose.yml", "docker-compose.yml", "docker-compose.yaml"}

// overrides 是有的話 compose 會一起讀的，只讀第一個找到的。
var overrides = []string{"compose.override.yml", "compose.override.yaml", "docker-compose.override.yml", "docker-compose.override.yaml"}

// Files 是開一個 compose 專案要讀哪些檔案。用 -f 指定檔案時 compose 不會自己找 override，不補上的話跟使用者在終端機開的不一樣。
func Files(program, files string) []string {
	out := strings.Split(files, ",")
	at := strings.LastIndexAny(files, "/\\") + 1
	if len(out) > 1 || !slices.Contains(Names, files[at:]) {
		return out
	}
	_, distro := wsl.Split(program)
	for _, name := range overrides {
		if _, err := os.Stat(wsl.Local(distro, files[:at]+name)); err == nil {
			return append(out, files[:at]+name)
		}
	}
	return out
}

func compose(program, files, project string) []string {
	args := []string{"compose"}
	_, distro := wsl.Split(program)
	for _, file := range Files(program, files) {
		if distro != "" {
			file = wsl.Path(file)
		}
		args = append(args, "-f", file)
	}
	if project != "" {
		args = append(args, "-p", project)
	}
	return args
}

// Lines 是執行 compose 要用的程式和參數。values 是另外填的變數放在哪個檔案，空白是沒有。
func Lines(program, files, project, values string, args ...string) (string, []string) {
	all := compose(program, files, project)
	if values != "" { // 指定了 --env-file，compose 就不會自己讀旁邊的 .env
		_, distro := wsl.Split(program)
		var extra []string
		for _, file := range []string{files[:strings.LastIndexAny(files, "/\\")+1] + ".env", values} {
			if _, err := os.Stat(wsl.Local(distro, file)); err == nil {
				if distro != "" {
					file = wsl.Path(file)
				}
				extra = append(extra, "--env-file", file)
			}
		}
		all = slices.Insert(all, 1, extra...)
	}
	return wsl.Args(program, append(all, args...)...)
}

// Service 是 compose 檔裡的一個服務。
type Service struct {
	Name     string   `json:"name"`
	Image    string   `json:"image"`
	Build    string   `json:"-"`        // Dockerfile 的位置，不用建置的是空白
	Builds   bool     `json:"builds"`   // 要自己建置
	Profiles []string `json:"profiles"` // 寫了 profile 的平常不會啟動
}

// Variable 是 compose 檔裡留給人填的。
type Variable struct {
	Name     string
	Default  string
	Required bool
}

// Plan 是 compose 檔的內容。只拿畫面需要的，環境變數的值可能是密碼。
type Plan struct {
	Name      string // compose 的專案名稱
	Services  []Service
	Variables []Variable
}

// Read 看 compose 檔裡有什麼。不會代入變數，所以少填也讀得出來，也不會讀到 .env 裡的值。
func Read(ctx context.Context, program, files string) (Plan, error) {
	args := compose(program, files, "")
	ask := func(more ...string) (string, error) {
		cmd := wsl.Command(ctx, program, slices.Concat(args, more)...)
		cmd.Env = offline(program, cmd.Environ())
		return output(cmd)
	}
	var wg sync.WaitGroup
	var names string
	var unknown error
	wg.Go(func() { names, unknown = ask("config", "--variables", "--format", "json") }) // 問一次快要一秒，兩個一起問
	text, err := ask("--profile", "*", "config", "--no-interpolate", "--format", "json")
	wg.Wait()
	if err != nil {
		return Plan{}, err
	}
	out, err := plan(text)
	if err == nil && unknown == nil { // 舊版的 compose 列不出變數，還是可以啟動
		out.Variables = variables(names)
	}
	return out, err
}

func plan(text string) (Plan, error) {
	var x struct {
		Name     string
		Services map[string]struct {
			Image    string
			Profiles []string
			Build    *struct{ Context, Dockerfile string }
		}
	}
	if err := json.Unmarshal([]byte(text), &x); err != nil {
		return Plan{}, err
	}
	out := Plan{Name: x.Name, Services: []Service{}, Variables: []Variable{}}
	for _, name := range slices.Sorted(maps.Keys(x.Services)) {
		s := x.Services[name]
		one := Service{Name: name, Image: s.Image, Builds: s.Build != nil, Profiles: append([]string{}, s.Profiles...)}
		if s.Build != nil && s.Build.Context != "" {
			file := cmp.Or(s.Build.Dockerfile, "Dockerfile")
			if !strings.HasPrefix(file, "/") && !strings.Contains(file, ":") {
				file = strings.TrimRight(s.Build.Context, "/\\") + "/" + file
			}
			one.Build = file
		}
		out.Services = append(out.Services, one)
	}
	return out, nil
}

func variables(text string) []Variable {
	out := []Variable{}
	var all map[string]struct {
		DefaultValue string
		Required     bool
	}
	if json.Unmarshal([]byte(text), &all) != nil { // 舊版只會印表格
		return out
	}
	for _, name := range slices.Sorted(maps.Keys(all)) {
		out = append(out, Variable{name, all[name].DefaultValue, all[name].Required})
	}
	return out
}

// Open 是啟動之後要用電腦上的哪個 port。
type Open struct {
	Port     int
	Protocol string
}

// resolved 是代入變數之後的 compose 檔，只有這些服務和它們需要的。values 和 env 跟啟動時給的一樣。裡面有密碼，不能送到畫面或寫進 log。
func resolved(ctx context.Context, program, files, project, values string, env []string, services []string) (string, error) {
	name, args := Lines(program, files, project, values, append([]string{"config", "--format", "json"}, services...)...)
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = offline(program, env)
	return output(cmd)
}

// Opens 是這些服務會用到電腦上的哪些 port。
func Opens(ctx context.Context, program, files, project, values string, env []string, services ...string) ([]Open, error) {
	text, err := resolved(ctx, program, files, project, values, env, services)
	if err != nil {
		return nil, err
	}
	return opening(text)
}

// Image 是啟動時要用的一個 image，和哪些服務用它。
type Image struct {
	Name     string   `json:"name"` // 空白是從 Dockerfile 建置
	Services []string `json:"services"`
	Loose    bool     `json:"loose"` // 沒有指定版本，每次下載都可能換成新的大版本
	Data     bool     `json:"data"`  // 資料庫這類，換了大版本可能讀不了原本的資料
}

var dataImage = regexp.MustCompile(`(?i)postg|pgvector|timescale|mysql|mariadb|percona|mongo|mssql|sqlserver|oracle|redis|valkey|elasticsearch|opensearch|cassandra|clickhouse|influxdb|neo4j|couch|cockroach|rabbitmq`)

// Images 是這些服務要用哪些 image。
func Images(ctx context.Context, program, files, project, values string, env []string, services ...string) ([]Image, error) {
	text, err := resolved(ctx, program, files, project, values, env, services)
	if err != nil {
		return nil, err
	}
	return images(text)
}

func images(text string) ([]Image, error) {
	var x struct {
		Services map[string]struct {
			Image string
			Build *struct{}
		}
	}
	if err := json.Unmarshal([]byte(text), &x); err != nil {
		return nil, err
	}
	out := []Image{}
	for _, service := range slices.Sorted(maps.Keys(x.Services)) {
		name := x.Services[service].Image
		if x.Services[service].Build != nil {
			name = ""
		}
		i := slices.IndexFunc(out, func(m Image) bool { return m.Name == name })
		if i < 0 {
			i, out = len(out), append(out, Image{Name: name, Loose: name != "" && loose(name), Data: dataImage.MatchString(name)})
		}
		out[i].Services = append(out[i].Services, service)
	}
	slices.SortFunc(out, func(a, b Image) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// loose 是沒有寫版本，或寫 latest。倉庫的位址也可能有冒號，所以只看最後一段。
func loose(name string) bool {
	if strings.Contains(name, "@") {
		return false
	}
	_, tag, _ := strings.Cut(name[strings.LastIndex(name, "/")+1:], ":")
	return tag == "" || tag == "latest"
}

// opening 只拿 port，其他的可能有密碼。別的網卡、一段範圍和沒有指定的不算。
func opening(text string) (out []Open, err error) {
	var x struct {
		Services map[string]struct {
			Ports []struct {
				HostIP    string `json:"host_ip"`
				Published string
				Protocol  string
			}
		}
	}
	if err := json.Unmarshal([]byte(text), &x); err != nil {
		return nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(x.Services)) {
		for _, p := range x.Services[name].Ports {
			if at, err := netip.ParseAddr(p.HostIP); err == nil && !at.IsLoopback() && !at.IsUnspecified() {
				continue
			}
			if n, err := strconv.Atoi(p.Published); err == nil && n > 0 {
				out = append(out, Open{n, cmp.Or(p.Protocol, "tcp")})
			}
		}
	}
	return out, nil
}

// Up 照 compose 檔建立並啟動，service 是空白就是全部。files 有好幾個時用逗號分隔，跟標籤的寫法一樣。
func Up(ctx context.Context, program, files, project, service string) error {
	args := append(compose(program, files, project), "up", "-d")
	if service != "" {
		args = append(args, service)
	}
	_, err := call(ctx, program, args...)
	return err
}

// Volume 是 container 存資料的地方。
type Volume struct {
	Name  string   `json:"name"`
	Path  string   `json:"path"`  // 在 container 裡的哪裡
	Users []string `json:"users"` // 還有哪些別的 container 在用
}

// Volumes 是這些 container 用了哪些 volume。對應到電腦資料夾的不算。
func Volumes(ctx context.Context, program string, names []string) ([]Volume, error) {
	out, err := call(ctx, program, append([]string{"inspect", "--format", "{{json .Mounts}}"}, names...)...)
	if err != nil {
		return nil, err
	}
	list, err := mounted(out)
	if err != nil {
		return nil, err
	}
	var wg sync.WaitGroup
	failed := make([]error, len(list))
	for i := range list {
		wg.Go(func() {
			var said string
			if said, failed[i] = call(ctx, program, "ps", "-a", "--filter", "volume="+list[i].Name, "--format", "{{.Names}}"); failed[i] != nil {
				return
			}
			for line := range strings.Lines(said) {
				if user, _, _ := strings.Cut(strings.TrimSpace(line), ","); user != "" && !slices.Contains(names, user) {
					list[i].Users = append(list[i].Users, user)
				}
			}
		})
	}
	wg.Wait()
	return list, errors.Join(failed...)
}

func mounted(text string) ([]Volume, error) {
	out := []Volume{}
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		var mounts []struct{ Type, Name, Destination string }
		if err := json.Unmarshal([]byte(line), &mounts); err != nil {
			return nil, err
		}
		for _, m := range mounts {
			if m.Type == "volume" && m.Name != "" && !slices.ContainsFunc(out, func(v Volume) bool { return v.Name == m.Name }) {
				out = append(out, Volume{Name: m.Name, Path: m.Destination, Users: []string{}})
			}
		}
	}
	return out, nil
}

// Remove 刪除停掉的 container，再刪 volumes。還在執行的 docker 會拒絕。
func Remove(ctx context.Context, program string, names, volumes []string) error {
	if _, err := call(ctx, program, append([]string{"rm"}, names...)...); err != nil || len(volumes) == 0 {
		return err
	}
	_, err := call(ctx, program, append([]string{"volume", "rm"}, volumes...)...)
	return err
}

// DropNetworks 刪掉一個 compose 專案自己的網路，container 都刪掉之後就沒有人用了。
func DropNetworks(ctx context.Context, program, project string) error {
	said, err := call(ctx, program, "network", "ls", "--filter", "label=com.docker.compose.project="+project, "--format", "{{.Name}}")
	if names := strings.Fields(said); err == nil && len(names) > 0 {
		_, err = call(ctx, program, append([]string{"network", "rm"}, names...)...)
	}
	return err
}

// Shell 是進到 container 裡面要執行的指令。有 bash 就用 bash。
func Shell(program, name string) []string {
	command, args := wsl.Args(program, "exec", "-it", name, "sh", "-c", "command -v bash >/dev/null 2>&1 && exec bash || exec sh")
	return append([]string{command}, args...)
}

var colors = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]")

// Logs 是一個 container 最後印的幾行。
func Logs(ctx context.Context, program, name string, lines int) (string, error) {
	cmd := wsl.Command(ctx, program, "logs", "--tail", strconv.Itoa(lines), name)
	runner.Hide(cmd)
	out, err := cmd.CombinedOutput() // 很多程式印在 stderr
	if err != nil {
		return "", failure(err, string(out))
	}
	return colors.ReplaceAllString(strings.ReplaceAll(string(out), "\r\n", "\n"), ""), nil
}

func call(ctx context.Context, program string, args ...string) (string, error) {
	return output(wsl.Command(ctx, program, args...))
}

func output(cmd *exec.Cmd) (string, error) {
	runner.Hide(cmd)
	var failed bytes.Buffer
	cmd.Stderr = &failed
	cmd.WaitDelay = 5 * time.Second // 中途取消時，podman 底下的 compose 可能還拿著輸出，會一直等不到結束
	out, err := cmd.Output()
	if err != nil {
		return "", failure(err, failed.String())
	}
	return string(out), nil
}

// Said 是把程式說的最後一行當成失敗的原因。
func Said(line string) error { return failure(errors.New(line), line) }

func failure(err error, said string) error {
	if errors.Is(err, exec.ErrNotFound) || wsl.NotFound(said) {
		return ErrMissing
	}
	if noCompose.MatchString(said) {
		return ErrNoCompose
	}
	if unfetched.MatchString(said) {
		return ErrRemote
	}
	if unreadable.MatchString(said) {
		return ErrUnreadable
	}
	if text := reason(said); text != "" {
		return errors.New(text)
	}
	return err
}

// ErrNoCompose 是有 docker 或 podman，但是沒有 compose。
var ErrNoCompose = lang.T("找不到 compose，請先安裝 Docker Compose")

var noCompose = regexp.MustCompile("(?i)'compose' is not a docker command|unknown command: docker compose|looking up compose provider failed")

// ErrRemote 是檔案裡引用了 git 網址或 OCI image，看 offline。
var ErrRemote = lang.T("compose 檔引用了網路上的檔案，DevDomain 不會下載")

var unfetched = regexp.MustCompile(`(?:git|OCI) remote resource is disabled by`)

// ErrUnreadable 是 podman 的 bug：它的服務從 container 複製過檔案之後，就讀不到任何 container 的 log，
// 要等服務閒置幾秒自己關掉才會好。https://github.com/podman-container-tools/podman/issues/29822
var ErrUnreadable = lang.T("Podman 暫時讀不到 log，請過幾秒再試")

var unreadable = regexp.MustCompile("unable to open a handle to the library")

// chatter 是跟失敗無關的：podman 說它改用哪個程式，和 compose 的警告。
var chatter = regexp.MustCompile("^>>>> Executing external compose provider|level=warning|^Error: executing .* exit status")

// Clean 拿掉顏色和跟結果無關的，沒有剩下東西是空白。
func Clean(line string) string {
	if line = strings.TrimSpace(colors.ReplaceAllString(line, "")); chatter.MatchString(line) {
		return ""
	}
	return line
}

// progress 是 compose 印的進度，例如 Container shop-db-1 Starting。
var progress = regexp.MustCompile(`^(Container|Network|Volume|Image) \S+\s+\w+$`)

// reason 是 docker 或 podman 說的第一行，後面幾行通常只是再說一次失敗了。
func reason(text string) string {
	for line := range strings.Lines(text) {
		if line = Clean(line); line != "" && !progress.MatchString(line) {
			return line
		}
	}
	return ""
}
