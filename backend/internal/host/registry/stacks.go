package registry

import (
	"cmp"
	"crypto/rand"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/host/wsl"
	"devdomain/lang"
)

// Stack 是從 compose 檔或 Dockerfile 建立的 container。container 刪掉之後還會留著，可以再建立一次。
type Stack struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"` // compose 的專案名稱。Dockerfile 的也是 container 和網域的名稱
	Engine     string            `json:"engine"`
	File       string            `json:"file"` // 使用者選的那個檔案
	Dockerfile bool              `json:"dockerfile"`
	Values     map[string]string `json:"values"` // compose 檔裡的變數，或 Dockerfile 的建置參數

	Services []string `json:"services"` // compose 檔裡要啟動哪幾個，空白是平常會啟動的全部

	Context string `json:"context"` // Dockerfile 建置的資料夾
	Target  string `json:"target"`
	Ports   string `json:"ports"`
	Env     string `json:"env"`
	EnvFile bool   `json:"envFile"` // 讀 Dockerfile 旁邊的 .env
	Keep    string `json:"keep"`

	Builds  bool     `json:"builds"`  // 有要自己建置的
	Watch   []string `json:"watch"`   // compose 檔裡用到哪些 Dockerfile
	Applied string   `json:"applied"` // 上次套用時檔案的內容，跟現在不一樣就是改過了
}

var stackName = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,62}$")

var errNoStack = lang.T("找不到這一項，可能已移除")

// StackPath 是某一項放在 DevDomain 資料夾裡的檔案。
func (r *Registry) StackPath(id, ext string) string {
	return filepath.Join(filepath.Dir(r.file), "stacks", id+ext)
}

// ComposeOf 是 compose 要讀哪個檔案。Dockerfile 的是 DevDomain 自己寫的。
func (r *Registry) ComposeOf(s Stack) string {
	if s.Dockerfile {
		return r.StackPath(s.ID, ".yaml")
	}
	return s.File
}

// NeedOf 是用這一項的寫法，跟專案需要的 container 一樣。
func (r *Registry) NeedOf(s Stack) Need {
	return Need{Engine: s.Engine, File: r.ComposeOf(s), Project: s.Name}
}

func (s Stack) clone() Stack {
	s.Services, s.Watch, s.Values = append([]string{}, s.Services...), append([]string{}, s.Watch...), maps.Clone(s.Values)
	if s.Values == nil {
		s.Values = map[string]string{}
	}
	return s
}

// Stacks 是全部，照加進來的順序。
func (r *Registry) Stacks() (out []Stack) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, s := range r.data.Stacks {
		out = append(out, s.clone())
	}
	return out
}

func (r *Registry) stack(id string) int {
	return slices.IndexFunc(r.data.Stacks, func(s Stack) bool { return s.ID == id })
}

func (r *Registry) Stack(id string) (Stack, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if i := r.stack(id); i >= 0 {
		return r.data.Stacks[i].clone(), nil
	}
	return Stack{}, errNoStack
}

// StackOf 是整個 compose 檔剛好是哪一項。
func (r *Registry) StackOf(n Need) (Stack, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.stackOf(n)
}

func (r *Registry) stackOf(n Need) (Stack, bool) {
	i := slices.IndexFunc(r.data.Stacks, func(s Stack) bool { return n.Name == "" && n.same(r.NeedOf(s)) })
	if i < 0 {
		return Stack{}, false
	}
	return r.data.Stacks[i].clone(), true
}

// Added 是用這個檔案新增過的那一項。新增過好幾次時是最早的。
func (r *Registry) Added(engine, file string) (Stack, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	i := slices.IndexFunc(r.data.Stacks, func(s Stack) bool { return s.Engine == engine && samePath(engine, s.File, file) })
	if i < 0 {
		return Stack{}, false
	}
	return r.data.Stacks[i].clone(), true
}

// SaveStack 新增或修改，ID 空白是新增。欄位寫得對不對，由呼叫的人先檢查。
func (r *Registry) SaveStack(s Stack) (Stack, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s = s.clone()
	s.Name, s.Env = strings.TrimSpace(s.Name), cleanEnv(s.Env)
	at := r.stack(s.ID)
	if s.ID != "" && at < 0 {
		return s, errNoStack
	}
	if at >= 0 { // 改了的話，已經建立的 container 就對不起來
		old := r.data.Stacks[at]
		s.Name, s.Engine, s.File, s.Dockerfile = old.Name, old.Engine, old.File, old.Dockerfile
	}
	id := cmp.Or(s.ID, strings.ToLower(rand.Text()[:8]))
	var ps config.Problems
	problem := func(field string, why *lang.Text) { ps = append(ps, config.NewProblem(s.ID, field, why)) }
	taken := func(x Stack) bool { return x.ID != s.ID && x.Engine == s.Engine && x.Name == s.Name }
	mine := s
	mine.ID = id
	need := r.NeedOf(mine)
	switch {
	case s.Name == "":
		problem("name", lang.T("請填寫名稱"))
	case !stackName.MatchString(s.Name):
		problem("name", lang.T("只能使用小寫英文、數字、- 和 _"))
	case slices.ContainsFunc(r.data.Stacks, taken), slices.ContainsFunc(r.crates, func(c Crate) bool {
		return c.Engine == s.Engine && ((c.Project == s.Name && !samePath(s.Engine, c.File, need.File)) || (s.Dockerfile && c.Name == s.Name && !samePath(s.Engine, c.File, need.File)))
	}):
		problem("name", lang.T("名稱已使用"))
	}
	if !wsl.Valid(s.Engine) {
		problem("engine", lang.T("必須是 docker 或 podman 的 container"))
	}
	if len(ps) > 0 {
		return s, ps
	}
	if s.ID = id; at < 0 {
		r.data.Stacks = append(r.data.Stacks, s)
	} else {
		s.Applied = r.data.Stacks[at].Applied
		r.data.Stacks[at] = s
	}
	return s.clone(), r.save()
}

// Apply 記下現在用的是哪一版的檔案。
func (r *Registry) Apply(id, mark string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.stack(id)
	if i < 0 {
		return nil // 剛剛被移除了
	}
	r.data.Stacks[i].Applied = mark
	return r.save()
}

// DropStack 從清單移除，container 照樣留著。DevDomain 寫的檔案一起刪掉，之後沒辦法再建立，所以也從群組拿掉。
func (r *Registry) DropStack(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.stack(id)
	if i < 0 {
		return errNoStack
	}
	need, made := r.NeedOf(r.data.Stacks[i]), r.data.Stacks[i].Dockerfile
	r.data.Stacks = slices.Delete(r.data.Stacks, i, i+1)
	if made {
		for j := range r.data.Groups {
			r.data.Groups[j].Containers = slices.DeleteFunc(slices.Clone(r.data.Groups[j].Containers), func(x Supply) bool { return need.same(x.Need) })
		}
		r.dropEmpty()
	}
	for _, ext := range []string{".yaml", ".env", ".log"} {
		if err := os.Remove(r.StackPath(id, ext)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return r.save()
}

// BuildWait 是建置和下載 image 最多等多久，said 是使用者填的寫法。
func (r *Registry) BuildWait() (limit time.Duration, said string) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	said = r.data.Settings.BuildWait
	limit, _ = config.ParseDuration(said) // 讀進來和存進來時都檢查過了
	return limit, said
}

// LookDepth 是找 compose 檔和 Dockerfile 時往下看幾層。
func (r *Registry) LookDepth() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.data.Settings.LookDepth
}
