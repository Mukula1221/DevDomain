// Package project 從資料夾認出是哪個專案、哪個分支、哪個 server。
package project

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"devdomain/internal/host/scan"
)

// Place 是一個 server 在專案裡的位置。
type Place struct {
	Main   string // 專案的主資料夾
	Copy   string // worktree 的名稱，主資料夾是空白
	Root   string // 這一份的資料夾
	Branch string
	Server string // 從 Root 到 server 資料夾的相對路徑，最上層是 .
}

// 有這些檔案的資料夾，當作一個 server。
var markers = []string{
	"package.json", "*.csproj", "*.fsproj", "*.vbproj", "go.mod", "pyproject.toml", "requirements.txt", "manage.py",
	"pom.xml", "build.gradle", "build.gradle.kts", "Cargo.toml", "composer.json", "Gemfile", "deno.json",
}

// Locate 從資料夾往上找 git 專案。
func Locate(folder string) (Place, bool) {
	if folder == "" {
		return Place{}, false
	}
	folder = Native(folder)
	// 同一個資料夾可能有好幾種寫法，例如大小寫或 PROGRA~1 這種短檔名，先統一
	if real, err := filepath.EvalSymlinks(folder); err == nil {
		folder = real
	}
	for root := folder; ; root = filepath.Dir(root) {
		if p, ok := readGit(root); ok {
			p.Server = serverIn(root, folder)
			return p, true
		}
		if root == filepath.Dir(root) {
			return Place{}, false
		}
	}
}

func readGit(root string) (Place, bool) {
	git := filepath.Join(root, ".git")
	info, err := os.Stat(git)
	if err != nil {
		return Place{}, false
	}
	p := Place{Main: root, Root: root}
	if !info.IsDir() { // worktree 的 .git 是一個檔案，寫著真正的位置
		b, err := os.ReadFile(git)
		target, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir:")
		if err != nil || !ok {
			return Place{}, false
		}
		git = filepath.FromSlash(strings.TrimSpace(target))
		if !filepath.IsAbs(git) {
			git = filepath.Join(root, git)
		}
		if list := filepath.Dir(git); filepath.Base(list) == "worktrees" {
			if p.Main = strings.TrimSuffix(filepath.Dir(list), ".git"); filepath.Base(filepath.Dir(list)) == ".git" {
				p.Main = filepath.Dir(filepath.Dir(list))
			}
			if real, err := filepath.EvalSymlinks(p.Main); err == nil {
				p.Main = real
			}
			if p.Copy = copyName(root, p.Main); p.Copy == "main" {
				p.Copy = "" // 只有 worktree、沒有主資料夾的專案，常把其中一個叫 main
			}
		}
	}
	p.Branch = branch(filepath.Join(git, "HEAD"))
	return p, true
}

// copyName 用 worktree 的資料夾名稱，去掉開頭重複的專案名稱：shop-fix-cart 變成 fix-cart。
func copyName(root, main string) string {
	name := Slug(filepath.Base(root))
	if short, ok := strings.CutPrefix(name, Slug(filepath.Base(main))+"-"); ok {
		return short
	}
	return name
}

func branch(head string) string {
	b, err := os.ReadFile(head)
	if err != nil {
		return ""
	}
	text := strings.TrimSpace(string(b))
	if name, ok := strings.CutPrefix(text, "ref: refs/heads/"); ok {
		return name
	}
	return text[:min(len(text), 7)]
}

func serverIn(root, folder string) string {
	relative := func(dir string) string {
		rel, err := filepath.Rel(root, dir)
		if err != nil {
			return "."
		}
		return filepath.ToSlash(rel)
	}
	for dir := folder; ; dir = filepath.Dir(dir) {
		if slices.ContainsFunc(markers, func(pattern string) bool {
			found, _ := filepath.Glob(filepath.Join(escapeGlob(dir), pattern))
			return len(found) > 0
		}) {
			return relative(dir)
		}
		if dir == root || dir == filepath.Dir(dir) {
			return relative(folder)
		}
	}
}

var globChars = regexp.MustCompile(`[*?\[]`)

func escapeGlob(path string) string {
	return globChars.ReplaceAllString(path, "[$0]")
}

// 只往這些程式的上層找。從編輯器或檔案總管打開的，資料夾不一定是 server 的。
var runners = []string{"cmd", "powershell", "pwsh", "bash", "sh", "zsh", "fish", "node", "npm", "npx", "pnpm", "yarn", "bun", "dotnet", "python", "python3", "make", "just", "task"}

var built = regexp.MustCompile(`[\\/]bin[\\/](Debug|Release)[\\/]`)

// LocateProcess 認出程式屬於哪個專案。依序看：編譯出來的執行檔、工作資料夾、指令裡的路徑、上層程式的指令。
func LocateProcess(p scan.Process, parent func(pid int) (scan.Process, error)) (Place, bool) {
	paths := pathsIn(p.Command)
	for _, path := range paths {
		if built.MatchString(path) { // dotnet run --project 時，工作資料夾不一定是專案的
			if place, ok := Locate(folderOf(path)); ok {
				return place, true
			}
		}
	}
	if place, ok := Locate(p.Folder); ok {
		return place, true
	}
	if place, ok := locateAny(paths); ok {
		return place, true
	}
	if p.Folder != "" {
		return Place{}, false // 看得到資料夾而且不在專案裡，再往上找只會認錯
	}
	for range 5 {
		up, err := parent(p.Parent)
		if err != nil || !slices.Contains(runners, strings.ToLower(up.Name)) {
			break
		}
		if place, ok := Locate(up.Folder); ok {
			return place, true
		}
		if place, ok := locateAny(pathsIn(up.Command)); ok {
			return place, true
		}
		p = up
	}
	return Place{}, false
}

func locateAny(paths []string) (Place, bool) {
	for _, path := range paths {
		if place, ok := Locate(folderOf(path)); ok {
			return place, true
		}
	}
	return Place{}, false
}

func folderOf(path string) string {
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		return filepath.Dir(path)
	}
	return path
}

var pathStart = regexp.MustCompile(`[A-Za-z]:[\\/]|(?:^|[\s"'=])/`)

// pathsIn 找出指令裡真的存在的路徑。路徑可能有空白，所以從最長的開始試。
func pathsIn(command string) []string {
	var out []string
	for _, at := range pathStart.FindAllStringIndex(command, -1) {
		text := command[at[0]:]
		if strings.ContainsAny(text[:1], " \t\"'=") {
			text = text[1:]
		}
		if end := strings.IndexAny(text, "\"'<>|&;*?\r\n"); end >= 0 {
			text = text[:end]
		}
		for text = strings.TrimSpace(text); text != ""; {
			path := Native(text)
			// 套件自己的資料夾不是 server，往上取到專案
			if i := strings.Index(filepath.ToSlash(path), "/node_modules/"); i >= 0 {
				path = path[:i]
			}
			if _, err := os.Stat(path); err == nil && len(path) > 3 {
				out = append(out, filepath.Clean(path))
				break
			}
			cut := strings.LastIndexAny(text, " \t")
			if cut < 0 {
				break
			}
			text = strings.TrimSpace(text[:cut])
		}
	}
	return out
}

var gitBashDrive = regexp.MustCompile(`^/([A-Za-z])/`)

// Native 把 Git Bash 的 /c/work 換成 C:/work。
func Native(path string) string {
	if filepath.Separator == '\\' {
		return gitBashDrive.ReplaceAllString(path, "$1:/")
	}
	return path
}
