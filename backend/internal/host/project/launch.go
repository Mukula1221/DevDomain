package project

import (
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"devdomain/lang"
)

// Launch 是啟動一個 server 要用的指令和環境變數。
type Launch struct {
	Command string
	Env     []string
}

var scriptNames = []string{"dev", "start", "serve"}

// Command 猜這個資料夾的 server 怎麼啟動，猜不到是空白。
func Command(folder, root string) string {
	if p, ok := readPackage(folder); ok {
		for _, name := range scriptNames {
			if p.Scripts[name] == "" {
				continue
			}
			tool, _ := packageManager(folder, root)
			if name == "start" {
				return tool + " start"
			}
			return tool + " run " + name
		}
		return ""
	}
	if len(dotnetProjects(folder)) > 0 {
		return "dotnet run"
	}
	return ""
}

func dotnetProjects(folder string) (out []string) {
	for _, pattern := range []string{"*.csproj", "*.fsproj", "*.vbproj"} {
		found, _ := filepath.Glob(filepath.Join(escapeGlob(folder), pattern))
		out = append(out, found...)
	}
	return out
}

// Upward 從 folder 往上找到 root，找到就停。root 是空白就找到最上層。
func Upward(folder, root string, found func(dir string) bool) (string, bool) {
	for dir := folder; ; dir = filepath.Dir(dir) {
		if found(dir) {
			return dir, true
		}
		if dir == root || dir == filepath.Dir(dir) {
			return "", false
		}
	}
}

func exists(dir string, names ...string) bool {
	return slices.ContainsFunc(names, func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	})
}

var lockfiles = []struct{ file, tool string }{
	{"pnpm-lock.yaml", "pnpm"}, {"yarn.lock", "yarn"}, {"bun.lock", "bun"}, {"bun.lockb", "bun"}, {"package-lock.json", "npm"}, {"npm-shrinkwrap.json", "npm"},
}

// packageManager 看最近的 lockfile 決定用哪一套工具。where 是 lockfile 的資料夾，沒有 lockfile 就是 folder。
func packageManager(folder, root string) (tool, where string) {
	tool = "npm"
	where, ok := Upward(folder, root, func(dir string) bool {
		for _, x := range lockfiles {
			if exists(dir, x.file) {
				tool = x.tool
				return true
			}
		}
		return false
	})
	if !ok {
		where = folder
	}
	return tool, where
}

// NotInstalled 套件還沒裝時，回傳要給使用者看的說明，裝好了是空白。新的 worktree 常常忘記裝。
func NotInstalled(folder, root, command string) *lang.Text {
	p, ok := readPackage(folder)
	if !ok || len(p.Dependencies)+len(p.DevDependencies) == 0 || !slices.Contains([]string{"npm", "npx", "pnpm", "yarn", "bun", "bunx", "node"}, program(command)) {
		return nil
	}
	if _, ok := Upward(folder, root, func(dir string) bool { return exists(dir, "node_modules", ".pnp.cjs", ".pnp.js") }); ok {
		return nil
	}
	tool, where := packageManager(folder, root)
	install := tool + " install"
	if exists(where, "package-lock.json") {
		install = "npm ci"
	}
	return lang.T("尚未安裝套件。請在{where}執行{install}，再重新啟動。", where, install)
}

// Installer 是照 lockfile 安裝套件的指令，和要在哪個資料夾執行。沒有 lockfile 是 false，那種安裝會在專案裡多出一個檔案。
func Installer(folder, root string) (command, where string, ok bool) {
	where, ok = Upward(folder, root, func(dir string) bool {
		switch {
		case exists(dir, "pnpm-lock.yaml"):
			command = "pnpm install --frozen-lockfile"
		case exists(dir, "yarn.lock") && exists(dir, ".yarnrc.yml"): // yarn 2 以後的設定檔
			command = "yarn install --immutable"
		case exists(dir, "yarn.lock"):
			command = "yarn install --frozen-lockfile"
		case exists(dir, "bun.lock", "bun.lockb"):
			command = "bun install --frozen-lockfile"
		case exists(dir, "package-lock.json"):
			command = "npm ci"
		}
		return command != ""
	})
	return command, where, ok
}

// 路徑有空白時會用引號包起來，整段算一個字。
var wordPattern = regexp.MustCompile(`"[^"]*"\S*|'[^']*'\S*|\S+`)

func words(command string) []string { return wordPattern.FindAllString(command, -1) }

// program 是指令的第一個字，不含路徑和 .cmd、.exe。
func program(command string) string {
	if all := words(command); len(all) > 0 {
		return toolName(all[0])
	}
	return ""
}

// Programs 是一行指令裡執行了哪些程式，例如 cd api && dotnet run 是 cd 和 dotnet。寫了完整路徑的不算。
func Programs(command string) (out []string) {
	for _, part := range separators.Split(command, -1) {
		if all := words(part); len(all) > 0 && !strings.ContainsAny(all[0], `/\`) {
			out = append(out, toolName(all[0]))
		}
	}
	return out
}

func toolName(word string) string {
	name := strings.ToLower(path.Base(strings.ReplaceAll(strings.Trim(word, `"'`), `\`, "/")))
	for _, ext := range []string{".cmd", ".exe", ".js", ".mjs"} {
		name = strings.TrimSuffix(name, ext)
	}
	return name
}

var runScript = regexp.MustCompile(`^(npm|pnpm|yarn|bun)(?:\.cmd)?\s+(?:(?:run|run-script)\s+)?([\w:.-]+)`)

// Prepare 把 port 帶進指令。寫了 {port} 就換那個地方，不然看是什麼工具。
// usual 是平常的 port，用來選 launchSettings.json 裡的哪一組。
func Prepare(folder, command string, port, usual int) Launch {
	number := strconv.Itoa(port)
	out := Launch{Command: strings.ReplaceAll(command, "{port}", number), Env: []string{"BROWSER=none"}}
	marked := out.Command != command
	if program(command) == "dotnet" {
		if !marked {
			dotnet(&out, folder, usual)
			out.Env = append(out.Env, "ASPNETCORE_URLS=http://localhost:"+number)
		}
		return out
	}
	out.Env = append(out.Env, "PORT="+number)
	if marked {
		return out
	}
	script := command
	if m := runScript.FindStringSubmatch(command); m != nil {
		p, _ := readPackage(folder)
		script = p.Scripts[m[2]]
		if m[1] == "npm" && !strings.Contains(command+" ", " -- ") && takesPort(script) {
			out.Command += " --" // npm 要多寫這個，後面的參數才會交給裡面的指令
		}
	}
	if takesPort(script) {
		out.Command += " --port " + number
	}
	return out
}

type portTool struct {
	usual int      // 沒指定時開在哪個 port
	sub   []string // 會開 server 的子指令，nil 代表除了 build 這類都會
}

// 這些工具在後面加 --port 就能指定 port，就算前面已經寫過也是用最後一個。
var portTools = map[string]portTool{
	"next": {3000, []string{"dev", "start"}}, "vite": {5173, nil}, "ng": {4200, []string{"serve", "s", "dev"}}, "astro": {4321, []string{"dev", "preview"}},
	"nuxt": {3000, []string{"dev", "preview"}}, "nuxi": {3000, []string{"dev", "preview"}}, "webpack": {8080, []string{"serve"}}, "webpack-dev-server": {8080, nil},
	"vue-cli-service": {8080, []string{"serve"}}, "remix": {5173, []string{"vite:dev"}}, "react-router": {5173, []string{"dev"}}, "gatsby": {8000, []string{"develop"}},
	"parcel": {1234, nil}, "expo": {8081, []string{"start"}}, "rsbuild": {3000, []string{"dev", "preview"}}, "storybook": {6006, []string{"dev"}},
	"docusaurus": {3000, []string{"start"}}, "vitepress": {5173, []string{"dev"}},
}

var notServing = []string{"build", "optimize", "watch"}

// 放在工具前面、不影響參數的指令。
var wrappers = []string{"npx", "bunx", "cross-env", "env", "node", "dotenv", "dotenvx", "exec"}

var separators = regexp.MustCompile(`&&|\|\||[;|&]`)

func takesPort(script string) bool {
	_, ok := toolIn(script)
	return ok
}

// DefaultPort 是檔案裡沒寫 port 時，這種工具平常開在哪裡。
func DefaultPort(folder string) int {
	p, ok := readPackage(folder)
	if !ok {
		return 5000 // ASP.NET Core
	}
	for _, name := range scriptNames {
		if tool, ok := toolIn(p.Scripts[name]); ok {
			return tool.usual
		}
	}
	return 3000
}

// toolIn 找出指令最後面用的是哪個工具。參數是加在最後面的，所以只看最後一個指令。
func toolIn(script string) (portTool, bool) {
	parts := separators.Split(script, -1)
	all := words(parts[len(parts)-1])
	for i, word := range all {
		name := toolName(word)
		tool, known := portTools[name]
		switch {
		case known:
			next := ""
			for _, w := range all[i+1:] {
				if !strings.HasPrefix(w, "-") {
					next = w
					break
				}
			}
			if tool.sub == nil {
				return tool, !slices.Contains(notServing, next)
			}
			return tool, slices.Contains(tool.sub, next)
		case !slices.Contains(wrappers, name) && !strings.HasPrefix(word, "-") && !strings.Contains(word, "="):
			return portTool{}, false
		}
	}
	return portTool{}, false
}

// dotnet 讓 dotnet run 不要用 launchSettings.json 的網址，但是其他設定照用。
func dotnet(out *Launch, folder string, usual int) {
	after := func(word string) int { // 這個字在指令裡的哪裡結束
		for _, at := range wordPattern.FindAllStringIndex(out.Command, -1) {
			if out.Command[at[0]:at[1]] == word {
				return at[1]
			}
		}
		return -1
	}
	at := after("run")
	if at < 0 {
		at = after("watch")
	}
	if at < 0 || strings.Contains(out.Command, "launch-profile") || after("-lp") >= 0 {
		return
	}
	out.Command = out.Command[:at] + " --no-launch-profile" + out.Command[at:]
	profiles := launchProfiles(folder)
	if len(profiles) == 0 {
		return
	}
	i := max(0, slices.IndexFunc(profiles, func(p launchProfile) bool { return p.port() == usual }))
	for _, name := range slices.Sorted(maps.Keys(profiles[i].Environment)) {
		out.Env = append(out.Env, name+"="+profiles[i].Environment[name])
	}
	if args := profiles[i].Args; args != "" && !strings.Contains(out.Command, " -- ") {
		out.Command += " -- " + args
	}
}
