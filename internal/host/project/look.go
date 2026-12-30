package project

import (
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Look 是從 server 的檔案看出來的事。
type Look struct {
	Front bool // 是不是前端
	Port  int  // 檔案裡寫的 port，沒寫是 0
}

// 用到這些套件的，當作前端的開發 server。
var frontPackages = []string{
	"next", "nuxt", "vite", "astro", "gatsby", "parcel", "react-scripts", "webpack-dev-server", "@angular/core", "@vue/cli-service",
	"@remix-run/dev", "@react-router/dev", "@sveltejs/kit", "expo",
}

type packageFile struct {
	Scripts         map[string]string `json:"scripts"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
	Volta           struct {
		Node string `json:"node"`
	} `json:"volta"`
}

var portInScript = regexp.MustCompile(`(?:^|\s)(?:-p|--port)[ =]+(\d{2,5})\b|\bPORT=(\d{2,5})\b`)

// Inspect 看 server 的資料夾。讀不懂的檔案當作沒寫。
func Inspect(folder string) Look {
	if p, ok := readPackage(folder); ok {
		look := Look{Front: p.front()}
		for _, name := range scriptNames {
			if m := portInScript.FindStringSubmatch(p.Scripts[name]); m != nil {
				look.Port, _ = strconv.Atoi(m[1] + m[2]) // 兩種寫法只會有一種有值
				break
			}
		}
		return look
	}
	return Look{Port: launchPort(folder)}
}

func readPackage(folder string) (packageFile, bool) {
	var p packageFile
	return p, readJSON(filepath.Join(folder, "package.json"), &p)
}

// NodeVersion 是這個資料夾寫明要用的 Node 版本，還有寫在哪個檔案。
func NodeVersion(folder string) (version, file string) {
	for _, name := range []string{".nvmrc", ".node-version"} {
		b, _ := os.ReadFile(filepath.Join(folder, name)) // 沒有這個檔案就是空的
		for line := range strings.Lines(string(b)) {
			line, _, _ = strings.Cut(line, "#")
			if line = strings.TrimSpace(line); line != "" {
				return line, name
			}
		}
	}
	p, _ := readPackage(folder)
	return p.Volta.Node, "package.json"
}

func (p packageFile) front() bool {
	return slices.ContainsFunc(frontPackages, func(name string) bool {
		return p.Dependencies[name] != "" || p.DevDependencies[name] != ""
	})
}

func readJSON(file string, into any) bool {
	b, err := os.ReadFile(file)
	return err == nil && json.Unmarshal(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), into) == nil
}

type launchProfile struct {
	CommandName string            `json:"commandName"`
	URLs        string            `json:"applicationUrl"`
	Args        string            `json:"commandLineArgs"`
	Environment map[string]string `json:"environmentVariables"`
}

// port 是 http 的那個 port，沒有寫是 0。
func (p launchProfile) port() int {
	for raw := range strings.SplitSeq(p.URLs, ";") {
		if u, err := url.Parse(strings.TrimSpace(raw)); err == nil && u.Scheme == "http" {
			if n, _ := strconv.Atoi(u.Port()); n > 0 {
				return n
			}
		}
	}
	return 0
}

// launchProfiles 讀 ASP.NET Core 的 launchSettings.json，照檔案裡的順序，只留 dotnet run 會用的。
func launchProfiles(folder string) []launchProfile {
	var file struct {
		Profiles json.RawMessage `json:"profiles"`
	}
	if !readJSON(filepath.Join(folder, "Properties", "launchSettings.json"), &file) {
		return nil
	}
	var out []launchProfile
	d := json.NewDecoder(bytes.NewReader(file.Profiles)) // 直接讀成 map 會失去順序
	d.Token()
	for d.More() {
		var p launchProfile
		if _, err := d.Token(); err != nil {
			break
		}
		if err := d.Decode(&p); err != nil {
			break
		}
		if p.CommandName == "Project" {
			out = append(out, p)
		}
	}
	return out
}

func launchPort(folder string) int {
	for _, p := range launchProfiles(folder) {
		if n := p.port(); n > 0 {
			return n
		}
	}
	return 0
}

// SkipFolders 裡面是套件或編譯出來的東西。
var SkipFolders = []string{"node_modules", "bin", "obj", "dist", "build", "out", "vendor", "target", "coverage"}

// HasFront 看專案裡有沒有前端。
func HasFront(root string) bool {
	return search(root, func(dir string) bool {
		p, ok := readPackage(dir)
		return ok && p.front()
	})
}

var webProject = regexp.MustCompile(`Sdk="Microsoft\.NET\.Sdk\.Web"`)

// Servers 找出專案裡看起來可以啟動的資料夾。測試，和 .NET 裡不是網站的不算。
func Servers(root string) []string {
	out := []string{}
	search(root, func(dir string) bool {
		rel, _ := filepath.Rel(root, dir)
		if Command(dir, root) == "" || inTests(filepath.ToSlash(rel)) {
			return false
		}
		if files := dotnetProjects(dir); len(files) > 0 && !slices.ContainsFunc(files, func(file string) bool {
			b, err := os.ReadFile(file)
			return err == nil && webProject.Match(b)
		}) {
			return false
		}
		out = append(out, dir)
		return false
	})
	slices.Sort(out)
	return out
}

// search 從 root 一層一層往下看，最多往下三層。look 說找到了就停。
func search(root string, look func(dir string) bool) bool {
	level := []string{root}
	for range 4 {
		var next []string
		for _, dir := range level {
			if look(dir) {
				return true
			}
			entries, _ := os.ReadDir(dir) // 讀不到就當作裡面沒有
			for _, e := range entries {
				if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && !slices.Contains(SkipFolders, e.Name()) {
					next = append(next, filepath.Join(dir, e.Name()))
				}
			}
		}
		level = next
	}
	return false
}
