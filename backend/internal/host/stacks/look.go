// Package stacks 看懂資料夾裡的 compose 檔和 Dockerfile，並替 Dockerfile 寫一個 compose 檔。
package stacks

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"devdomain/internal/host/project"
)

// File 是找到的一個檔案。
type File struct {
	Path       string `json:"path"` // 完整的位置
	Name       string `json:"name"` // 相對於選的資料夾，用 / 分隔
	Dockerfile bool   `json:"dockerfile"`
}

// most 是最多列幾個，選到很大的資料夾時才不會列不完。
const most = 50

var (
	composeName    = regexp.MustCompile(`(?i)^(docker-)?compose([.-][\w.-]+)?\.ya?ml$`)
	dockerfileName = regexp.MustCompile(`(?i)^((docker|container)file([.-][\w.-]+)?|[\w.-]+\.(docker|container)file)$`)
	// 一起讀就好，不是自己一個
	overrideName = regexp.MustCompile(`(?i)\.override\.ya?ml$`)
)

// IsCompose 和 IsDockerfile 看檔名是哪一種。
func IsCompose(name string) bool { return composeName.MatchString(name) }

func IsDockerfile(name string) bool {
	return dockerfileName.MatchString(name) && !strings.HasSuffix(strings.ToLower(name), ".dockerignore")
}

// Find 找資料夾裡的檔案，往下看 depth 層。淺的在前面，compose 檔在 Dockerfile 前面。
func Find(folder string, depth int) ([]File, error) {
	out := []File{}
	if _, err := os.Stat(folder); err != nil {
		return nil, err
	}
	err := filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // 沒有權限看的就略過
		}
		name, err := filepath.Rel(folder, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name != "." && (strings.HasPrefix(d.Name(), ".") || slices.Contains(project.SkipFolders, d.Name()) || strings.Count(filepath.ToSlash(name), "/") >= depth) {
				return fs.SkipDir
			}
			return nil
		}
		compose, dockerfile := IsCompose(d.Name()) && !overrideName.MatchString(d.Name()), IsDockerfile(d.Name())
		if compose || dockerfile {
			out = append(out, File{path, filepath.ToSlash(name), dockerfile})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(out, func(a, b File) int {
		if a.Dockerfile != b.Dockerfile {
			if b.Dockerfile {
				return -1
			}
			return 1
		}
		if n := strings.Count(a.Name, "/") - strings.Count(b.Name, "/"); n != 0 {
			return n
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out[:min(len(out), most)], nil
}

// Arg 是要填的一格。
type Arg struct {
	Name     string `json:"name"`
	Default  string `json:"default"`
	Required bool   `json:"required"`
	Set      bool   `json:"set"` // .env 或電腦的環境變數已經有值
}

// Dockerfile 是從 Dockerfile 看出來的事。
type Dockerfile struct {
	Ports  []int    `json:"ports"`  // EXPOSE
	Keep   []string `json:"keep"`   // VOLUME
	Stages []string `json:"stages"` // FROM … AS
	Args   []Arg    `json:"args"`
}

var stage = regexp.MustCompile(`(?i)\sAS\s+([\w.-]+)\s*$`)

// Read 看懂 Dockerfile。看不懂的行就略過，建置時 docker 會說哪裡錯。
func Read(text string) Dockerfile {
	out := Dockerfile{Ports: []int{}, Keep: []string{}, Stages: []string{}, Args: []Arg{}}
	for _, line := range instructions(text) {
		word, rest, _ := strings.Cut(line, " ")
		rest = strings.TrimSpace(rest)
		switch strings.ToUpper(word) {
		case "FROM":
			if m := stage.FindStringSubmatch(" " + rest); m != nil {
				out.Stages = append(out.Stages, m[1])
			}
		case "EXPOSE":
			for _, part := range strings.Fields(rest) {
				number, protocol, _ := strings.Cut(part, "/")
				if n, err := strconv.Atoi(number); err == nil && !strings.EqualFold(protocol, "udp") && !slices.Contains(out.Ports, n) {
					out.Ports = append(out.Ports, n)
				}
			}
		case "VOLUME":
			for _, path := range strings.Fields(strings.NewReplacer("[", " ", "]", " ", ",", " ", `"`, " ").Replace(rest)) {
				if strings.HasPrefix(path, "/") && !strings.Contains(path, "$") && !slices.Contains(out.Keep, path) {
					out.Keep = append(out.Keep, path)
				}
			}
		case "ARG":
			for _, part := range strings.Fields(rest) {
				name, value, _ := strings.Cut(part, "=")
				value = strings.Trim(value, `"'`)
				// 同一個名稱可以在每個階段各寫一次，後面的通常沒有預設值
				if i := slices.IndexFunc(out.Args, func(a Arg) bool { return a.Name == name }); i < 0 {
					out.Args = append(out.Args, Arg{Name: name, Default: value})
				} else if out.Args[i].Default == "" {
					out.Args[i].Default = value
				}
			}
		}
	}
	return out
}

// instructions 拿掉註解，把用反斜線接起來的行合成一行。
func instructions(text string) (out []string) {
	var whole string
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if before, more := strings.CutSuffix(line, `\`); more {
			whole += before + " "
			continue
		}
		out, whole = append(out, whole+line), ""
	}
	return out
}

var envName = regexp.MustCompile(`^\s*(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=`)

// NamesIn 是 .env 檔裡有哪些變數。只看名稱，值可能是密碼。
func NamesIn(file string) (out []string) {
	b, _ := os.ReadFile(file) // 沒有這個檔案就是都沒有
	for line := range strings.Lines(string(b)) {
		if m := envName.FindStringSubmatch(line); m != nil {
			out = append(out, m[1])
		}
	}
	return out
}
