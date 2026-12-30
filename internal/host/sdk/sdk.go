// Package sdk 在啟動 server 之前，挑出專案要的 SDK 或 Node 版本，也處理使用者自己填的環境變數。
// 只決定這一次啟動的環境變數，不改專案的檔案，也不改電腦的設定。
package sdk

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/host/project"
	"devdomain/internal/host/runner"
	"devdomain/lang"
)

// Launch 是要啟動什麼。
type Launch struct {
	Folder, Root string // server 的資料夾，和專案的最上層
	Command      string
	Env          string // 使用者自己填的環境變數，一行一個
}

// Ready 是要另外加的環境變數。Using 是換成了哪個版本，沒有換是空白。
type Ready struct {
	Env   []string
	Using *lang.Text
}

// answerWithin 是問工具版本最多等多久。第一次執行可能要等防毒軟體掃描。
const answerWithin = 10 * time.Second

var nodeTools = []string{"node", "npm", "npx", "pnpm", "pnpx", "yarn", "corepack"}

// Prepare 決定這次啟動要加哪些環境變數。base 是原本的。找不到專案要的版本時，錯誤就是要給使用者看的說明。
func Prepare(ctx context.Context, base []string, l Launch) (Ready, error) {
	own, err := parse(l.Env)
	if err != nil {
		return Ready{}, err
	}
	var out Ready
	e := environ(slices.Clone(base))
	fixed := false
	for _, x := range own {
		line := x.name + "=" + e.expand(x.value)
		e, out.Env = append(e, line), append(out.Env, line)
		fixed = fixed || sameName(x.name, "PATH")
	}
	if fixed { // 使用者自己決定了
		return out, nil
	}
	programs := project.Programs(l.Command)
	uses := func(names ...string) bool {
		return slices.ContainsFunc(programs, func(p string) bool { return slices.Contains(names, p) })
	}
	var got pick
	switch {
	case uses("dotnet"):
		got, err = dotnet(ctx, e, l.Folder)
	case uses(nodeTools...):
		got, err = node(ctx, e, l.Folder, l.Root)
	default:
		got = python(l.Folder, l.Root, programs)
	}
	if err != nil || got.dir == "" {
		return out, err
	}
	path := got.dir
	if old := e.get("PATH"); old != "" {
		path += string(os.PathListSeparator) + old
	}
	out.Env = append(out.Env, "PATH="+path)
	if got.home != "" {
		out.Env = append(out.Env, got.home)
	}
	out.Using = got.using
	return out, nil
}

// pick 是挑到的版本。dir 要放到 PATH 最前面，home 是另外要設的環境變數。
type pick struct {
	dir, home string
	using     *lang.Text
}

type environ []string

func sameName(a, b string) bool {
	if runtime.GOOS == "windows" { // Windows 的環境變數不分大小寫，PATH 通常寫成 Path
		return strings.EqualFold(a, b)
	}
	return a == b
}

func (e environ) find(name string) (string, bool) {
	for _, line := range slices.Backward(e) { // 後面的會蓋掉前面的
		if k, v, ok := strings.Cut(line, "="); ok && sameName(k, name) {
			return v, true
		}
	}
	return "", false
}

func (e environ) get(name string) string { v, _ := e.find(name); return v }

// at 是某個環境變數指的資料夾底下的位置，沒有那個變數就是空白。
func (e environ) at(name string, more ...string) string {
	if dir := e.get(name); dir != "" {
		return filepath.Join(append([]string{dir}, more...)...)
	}
	return ""
}

func (e environ) home(more ...string) string {
	if runtime.GOOS == "windows" {
		return e.at("USERPROFILE", more...)
	}
	return e.at("HOME", more...)
}

func (e environ) folders() []string { return filepath.SplitList(e.get("PATH")) }

// which 找出 PATH 上的工具放在哪個資料夾。
// Which 在 env 的 PATH 裡找程式，找不到是空白。
func Which(env []string, name string) string {
	dir := environ(env).which(name)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, name) // Windows 的副檔名 os/exec 會自己補
}

func (e environ) which(name string) string {
	for _, dir := range e.folders() {
		if has(dir, name) {
			return dir
		}
	}
	return ""
}

var reference = map[bool]*regexp.Regexp{true: regexp.MustCompile(`%([^%=\s]+)%`), false: regexp.MustCompile(`\$(?:\{(\w+)\}|(\w+))`)}[runtime.GOOS == "windows"]

// expand 換掉引用的變數。沒有那個變數就照原樣，密碼裡剛好有 $ 才不會壞掉。
func (e environ) expand(value string) string {
	return reference.ReplaceAllStringFunc(value, func(text string) string {
		if v, ok := e.find(strings.Trim(text, "%${}")); ok {
			return v
		}
		return text
	})
}

type variable struct{ name, value string }

var nameRE = regexp.MustCompile(`^[^\s=]+$`)

func parse(text string) (out []variable, err error) {
	n := 0
	for line := range strings.Lines(text) {
		n++
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		if name = strings.TrimSpace(name); !ok || !nameRE.MatchString(name) {
			return nil, lang.T("第{line}行的格式應為「名稱=內容」，例如 JAVA_HOME={example}", n, map[bool]string{true: `C:\jdk-21`, false: "/opt/jdk-21"}[runtime.GOOS == "windows"])
		}
		out = append(out, variable{name, strings.TrimSpace(value)})
	}
	return out, nil
}

// Check 檢查使用者填的環境變數寫法對不對。
func Check(text string) error { _, err := parse(text); return err }

// Set 改掉其中一個變數，其他的照原樣。內容是空白就拿掉。
func Set(text, name, value string) string {
	var out []string
	done := value == ""
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		if k, _, _ := strings.Cut(line, "="); sameName(strings.TrimSpace(k), name) {
			if done {
				continue
			}
			line, done = name+"="+value, true
		}
		out = append(out, line)
	}
	if !done {
		out = append(out, name+"="+value)
	}
	return strings.Join(out, "\n")
}

func has(dir, name string) bool {
	info, err := os.Stat(filepath.Join(dir, name+suffix))
	return dir != "" && err == nil && !info.IsDir()
}

var errUnsure = lang.T("無法取得")

var number = regexp.MustCompile(`\d+(?:\.\d+)+\S*`)

// version 在 folder 裡問工具是哪一版。工具說沒有可以用的版本時回傳 *exec.ExitError，其他原因是 errUnsure。
func version(ctx context.Context, e environ, dir, name, folder string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, answerWithin)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(dir, name+suffix), "--version")
	cmd.Dir, cmd.Env = folder, e
	runner.Hide(cmd)
	b, err := cmd.Output()
	var refused *exec.ExitError
	if errors.As(err, &refused) && ctx.Err() == nil {
		return "", refused
	}
	if found := number.FindString(string(b)); err == nil && found != "" {
		return found, nil
	}
	return "", errUnsure
}

var sdkVersion = regexp.MustCompile(`"sdk"\s*:\s*\{[^}]*?"version"\s*:\s*"([^"]+)"`)

// dotnet 挑一個能用的 dotnet。它只找自己資料夾裡的 SDK，另外裝在使用者資料夾的不會看到。
// global.json 的規則很多，直接請每個 dotnet 自己看，不用照它的規則重寫一次。
func dotnet(ctx context.Context, e environ, folder string) (pick, error) {
	var file []byte
	if _, found := project.Upward(folder, "", func(dir string) bool {
		b, err := os.ReadFile(filepath.Join(dir, "global.json"))
		file = b
		return err == nil
	}); !found {
		return pick{}, nil
	}
	usual := e.which("dotnet")
	if usual != "" {
		var refused *exec.ExitError
		if _, err := version(ctx, e, usual, "dotnet", folder); !errors.As(err, &refused) {
			return pick{}, nil // 可以用。問不出來的話，照原本的試試看
		}
	}
	places := []string{e.get("DOTNET_ROOT"), e.at("LOCALAPPDATA", "Microsoft", "dotnet"), e.home(".dotnet"), e.at("ProgramFiles", "dotnet"), "/usr/local/share/dotnet", "/usr/share/dotnet", "/usr/lib/dotnet", "/usr/lib64/dotnet"}
	installed := sdksIn(usual)
	for _, dir := range places {
		if dir == usual || !has(dir, "dotnet") {
			continue
		}
		if v, err := version(ctx, e, dir, "dotnet", folder); err == nil {
			return pick{dir, "DOTNET_ROOT=" + dir, lang.Raw(".NET SDK " + v)}, nil
		}
		installed = append(installed, sdksIn(dir)...)
	}
	want := ""
	if m := sdkVersion.FindSubmatch(file); m != nil {
		want = " " + string(m[1])
	}
	return pick{}, lang.T("這個專案需要 .NET SDK{want}，{only}。請安裝後重新啟動：https://dotnet.microsoft.com/download", want, only(installed))
}

func sdksIn(dir string) (out []string) {
	found, _ := filepath.Glob(filepath.Join(dir, "sdk", "*", "dotnet.dll")) // 移除之後可能會留下空的資料夾
	for _, file := range found {
		out = append(out, filepath.Base(filepath.Dir(file)))
	}
	return out
}

// only 說明這台電腦有哪些版本。
func only(versions []string) *lang.Text {
	if len(versions) == 0 {
		return lang.T("這台電腦尚未安裝")
	}
	slices.SortFunc(versions, compare)
	return lang.T("這台電腦只有{versions}", lang.Join(slices.Compact(versions)))
}

func numbers(version string) (out []int) {
	for _, part := range strings.Split(strings.TrimPrefix(version, "v"), ".") {
		n, _ := strconv.Atoi(part)
		out = append(out, n)
	}
	return out
}

func compare(a, b string) int { return slices.Compare(numbers(a), numbers(b)) }

// nodeWanted 是看得懂的寫法：22、22.11、v22.11.0、22.x。lts/* 這種要上網才知道是哪一版，不檢查。
var nodeWanted = regexp.MustCompile(`^v?(\d+(?:\.\d+){0,2})(?:\.x)*$`)

func node(ctx context.Context, e environ, folder, root string) (pick, error) {
	want, file := "", ""
	if _, found := project.Upward(folder, root, func(dir string) bool { want, file = project.NodeVersion(dir); return want != "" }); !found {
		return pick{}, nil
	}
	m := nodeWanted.FindStringSubmatch(want)
	if m == nil {
		return pick{}, nil
	}
	want = m[1]
	fits := func(v string) bool { return strings.HasPrefix(strings.TrimPrefix(v, "v")+".", want+".") }
	var versions []string
	if usual := e.which("node"); usual != "" {
		v, err := version(ctx, e, usual, "node", folder)
		if errors.Is(err, errUnsure) || (err == nil && fits(v)) {
			return pick{}, nil
		}
		if err == nil {
			versions = append(versions, v)
		}
	}
	managers := []struct {
		name   string
		places []string
	}{
		{"nvm", []string{e.get("NVM_HOME"), e.get("NVM_DIR"), e.which("nvm"), e.at("APPDATA", "nvm"), e.home(".nvm")}},
		{"fnm", []string{e.get("FNM_DIR"), e.at("APPDATA", "fnm"), e.home(".local", "share", "fnm"), e.home("Library", "Application Support", "fnm"), e.home(".fnm")}},
		{"volta", []string{e.get("VOLTA_HOME"), e.at("LOCALAPPDATA", "Volta"), e.home(".volta")}},
	}
	best, dir, install := "", "", lang.T("請安裝後重新啟動。")
	for _, x := range slices.Backward(managers) {
		for _, place := range x.places {
			if place == "" {
				continue
			}
			if info, err := os.Stat(place); err == nil && info.IsDir() && x.name != "volta" { // volta 會自己下載
				install = lang.T("請執行{name} install {want}後重新啟動。", x.name, want)
			}
			for v, at := range nodesIn(place, 4) {
				versions = append(versions, v)
				if fits(v) && (best == "" || compare(v, best) > 0) {
					best, dir = v, at
				}
			}
		}
	}
	if best == "" {
		return pick{}, lang.T("這個專案需要 Node {want}（{file}），{only}。{install}", want, file, only(versions), install)
	}
	return pick{dir: dir, using: lang.Raw("Node " + best)}, nil
}

var versionFolder = regexp.MustCompile(`^v?(\d+\.\d+\.\d+)$`)

// nodesIn 找出版本管理工具裝好的 Node：版本 → 執行檔的資料夾。
// 每個工具、每一版放的層數都不一樣，但是都會有一層資料夾用版本號命名。
func nodesIn(dir string, levels int) map[string]string {
	out := map[string]string{}
	entries, _ := os.ReadDir(dir) // 讀不到就當作沒有裝
	for _, x := range entries {
		at := filepath.Join(dir, x.Name())
		if m := versionFolder.FindStringSubmatch(x.Name()); m != nil {
			for _, inside := range []string{"", "bin", "installation", "installation/bin"} {
				if bin := filepath.Join(at, filepath.FromSlash(inside)); has(bin, "node") {
					out[m[1]] = bin
					break
				}
			}
		} else if x.IsDir() && levels > 1 && !strings.HasPrefix(x.Name(), ".") && x.Name() != "node_modules" {
			for v, bin := range nodesIn(at, levels-1) {
				out[v] = bin
			}
		}
	}
	return out
}

// python 用專案自己的虛擬環境，跟在終端機先執行 activate 一樣。
func python(folder, root string, programs []string) (out pick) {
	project.Upward(folder, root, func(dir string) bool {
		for _, name := range []string{".venv", "venv"} {
			venv := filepath.Join(dir, name)
			bin := filepath.Join(venv, venvBin)
			if _, err := os.Stat(filepath.Join(venv, "pyvenv.cfg")); err != nil {
				continue
			}
			if slices.ContainsFunc(programs, func(p string) bool { return p == "py" || has(bin, p) }) {
				out = pick{bin, "VIRTUAL_ENV=" + venv, lang.T("{folder}的 Python", name)}
				return true
			}
		}
		return false
	})
	return out
}
