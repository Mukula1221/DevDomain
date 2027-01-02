package stacks

import (
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"devdomain/lang"
)

// Service 是 Dockerfile 的那一個 container 在 compose 檔裡的名稱。
const Service = "app"

// Build 是使用者填的，要怎麼建置和執行一個 Dockerfile。
type Build struct {
	Name    string // 也是 container 和網域的名稱
	File    string // Dockerfile 的位置
	Context string // 建置的資料夾
	Target  string // 建置到哪個階段，空白是最後一個
	Args    map[string]string
	Ports   string                   // 例如 3000, 8080:80
	Env     string                   // 一行一個
	EnvFile string                   // 空白是不讀
	Keep    string                   // 一行一個：/data、data:/data 或 ./src:/app
	At      func(path string) string // 把電腦上的位置換成 compose 看得到的，在 WSL 裡的寫法不一樣
}

var (
	portRE   = regexp.MustCompile(`^(?:(\d{1,5}):)?(\d{1,5})$`)
	volumeRE = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
	keyRE    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
	odd      = regexp.MustCompile(`[^a-zA-Z0-9]+`)
	drive    = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
)

// ports 只開給這台電腦。沒有寫要用哪個 port 時，由 docker 挑一個。
func ports(text string) (out []string, err error) {
	for _, part := range strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(", \t\n", r) }) {
		m := portRE.FindStringSubmatch(part)
		if m == nil {
			return nil, lang.T("port 格式錯誤：「{what}」，格式例如 3000 或 8080:3000", part)
		}
		for _, number := range m[1:] {
			if n, _ := strconv.Atoi(number); number != "" && (n < 1 || n > 65535) {
				return nil, lang.T("port 格式錯誤：「{what}」，格式例如 3000 或 8080:3000", part)
			}
		}
		out = append(out, "127.0.0.1:"+m[1]+":"+m[2])
	}
	return out, nil
}

// Fixed 是寫明要用電腦上哪幾個 port 的。
func Fixed(text string) ([]int, error) {
	all, err := ports(text)
	var out []int
	for _, one := range all {
		if n, err := strconv.Atoi(strings.Split(one, ":")[1]); err == nil { // 空白是由 docker 挑
			out = append(out, n)
		}
	}
	return out, err
}

func environment(text string) (map[string]string, error) {
	out := map[string]string{}
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		if name = strings.TrimSpace(name); !ok || !keyRE.MatchString(name) {
			return nil, lang.T("環境變數格式錯誤：「{what}」，格式例如 NODE_ENV=development", name)
		}
		out[name] = strings.TrimSpace(value)
	}
	return out, nil
}

type mount struct {
	Type     string `json:"type"`
	Source   string `json:"source"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"read_only,omitempty"`
}

// mounts 看懂要保留的資料夾，folder 是相對的位置從哪裡算。
func mounts(text, folder string, at func(string) string) (out []mount, volumes []string, err error) {
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		wrong := lang.T("資料夾格式錯誤：「{what}」，格式例如 /data 或 ./src:/app/src", line)
		rest, readOnly := strings.CutSuffix(line, ":ro")
		source, target := "", rest
		if i := strings.LastIndex(rest, ":/"); i >= 0 { // C:/work:/app 的第一個冒號是磁碟
			source, target = rest[:i], rest[i+1:]
		}
		if !strings.HasPrefix(target, "/") || target == "/" || strings.Contains(target, ":") || strings.Contains(drive.ReplaceAllString(source, ""), ":") {
			return nil, nil, wrong
		}
		if source == "" {
			source = strings.ToLower(strings.Trim(odd.ReplaceAllString(target, "_"), "_"))
		}
		if volumeRE.MatchString(source) {
			out, volumes = append(out, mount{"volume", source, target, readOnly}), append(volumes, source)
			continue
		}
		if rest, relative := strings.CutPrefix(filepathSlash(source), "."); relative && (rest == "" || strings.HasPrefix(rest, "/") || strings.HasPrefix(rest, ".")) {
			source = path.Join(filepathSlash(folder), filepathSlash(source))
		} else if !strings.HasPrefix(source, "/") && !drive.MatchString(source) && !strings.HasPrefix(source, `\\`) {
			return nil, nil, wrong
		}
		out = append(out, mount{"bind", at(source), target, readOnly})
	}
	return out, volumes, nil
}

func filepathSlash(p string) string { return strings.ReplaceAll(p, `\`, "/") }

// plain 讓 compose 照原樣用。沒有換的話，$ 後面會被當成變數。
func plain(text string) string { return strings.ReplaceAll(text, "$", "$$") }

func plainly(all map[string]string) map[string]string {
	out := map[string]string{}
	for name, value := range all {
		out[name] = plain(value)
	}
	return out
}

// Problem 是哪一格填錯。
type Problem struct {
	Field string
	Why   error
}

// Compose 寫出 compose 檔的內容。用 JSON 是因為 compose 也讀得懂，不用另外寫 YAML。
func (b Build) Compose() ([]byte, []Problem) {
	var wrong []Problem
	check := func(field string, err error) {
		if err != nil {
			wrong = append(wrong, Problem{field, err})
		}
	}
	open, err := ports(b.Ports)
	check("ports", err)
	env, err := environment(b.Env)
	check("env", err)
	folders, volumes, err := mounts(b.Keep, b.Context, b.At)
	check("keep", err)
	if len(wrong) > 0 {
		return nil, wrong
	}
	for i := range folders {
		folders[i].Source = plain(folders[i].Source)
	}
	build := map[string]any{"context": plain(b.At(b.Context)), "dockerfile": plain(b.At(b.File))}
	if b.Target != "" {
		build["target"] = b.Target
	}
	if len(b.Args) > 0 {
		build["args"] = plainly(b.Args)
	}
	service := map[string]any{"build": build, "container_name": b.Name, "labels": map[string]string{"devdomain.domain": b.Name}}
	if len(open) > 0 {
		service["ports"] = open
	}
	if len(env) > 0 {
		service["environment"] = plainly(env)
	}
	if b.EnvFile != "" {
		service["env_file"] = []string{plain(b.At(b.EnvFile))}
	}
	if len(folders) > 0 {
		service["volumes"] = folders
	}
	all := map[string]any{"name": b.Name, "services": map[string]any{Service: service}}
	if len(volumes) > 0 {
		named := map[string]any{}
		for _, v := range volumes {
			named[v] = map[string]any{}
		}
		all["volumes"] = named
	}
	text, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return nil, []Problem{{"other", err}}
	}
	return text, nil
}

var escaped = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`)

// Values 寫成 compose 讀得懂的 .env。不用單引號包，最後一個字是 \ 時會把結尾的引號吃掉。
func Values(all map[string]string) []byte {
	names := make([]string, 0, len(all))
	for name := range all {
		names = append(names, name)
	}
	slices.Sort(names)
	var out strings.Builder
	for _, name := range names {
		out.WriteString(name + `="` + escaped.Replace(all[name]) + "\"\n")
	}
	return []byte(out.String())
}
