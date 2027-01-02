// Package view 看懂 devdomain-host 的狀態：找專案、算網址、等啟動的結果。
// devdomain server 指令、右下角的小圖示和給 AI 的功能都用這一份，說法和規則才會一致。
package view

import (
	"path"
	"slices"
	"strings"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/filesys"
	"devdomain/internal/host/registry"
	"devdomain/internal/reply"
	"devdomain/lang"
)

// State 是 devdomain-host 回答的狀態。
type State struct {
	Version  string `json:"version"`
	Elevated bool   `json:"elevated"` // 用系統管理員身分在跑
	Started  int64  `json:"started"`  // 什麼時候開始跑的，用來分辨是不是重開過
	// 開在哪些 port。改過設定之後，要重開才會換成新的
	Port      int          `json:"port"`
	HTTPSPort int          `json:"httpsPort"`
	UIPort    int          `json:"uiPort"` // 管理畫面，cmd 版沒有，是 0
	Update    Upgrade      `json:"update"`
	Shares    []Share      `json:"shares"`   // 正在分享給手機看的
	CanLogin  bool         `json:"canLogin"` // 可以選登入時打開 DevDomain
	Disk      filesys.Disk `json:"disk"`     // 放伺服器 log 的磁碟，問不到是零
	// Stacks 是從檔案建立的 container 裡，正在處理的，和啟動失敗、還沒處理的
	Stacks []StackState `json:"stacks"`
	registry.State
}

// Upgrade 是 DevDomain 自己的更新做到哪裡。
type Upgrade struct {
	Newer  string `json:"newer"` // 管理程式查到、使用者沒有略過的新版
	To     string `json:"to"`
	Step   string `json:"step"` // 空白是沒有在更新
	Done   int64  `json:"done"`
	Total  int64  `json:"total"`
	Why    string `json:"why"`    // 失敗的原因
	Ready  string `json:"ready"`  // 已經下載好，還沒換上的版本
	Cannot string `json:"cannot"` // 這一份不能自己更新的原因，空白是可以

	why error // Why 的原文，換語言用
}

// In 用某一種語言說失敗的原因。
func (u Upgrade) In(c lang.Code) string { return lang.Say(c, u.why) }

// Because 換掉失敗的原因，nil 是沒有失敗。
func (u Upgrade) Because(why error) Upgrade {
	u.Why, u.why = "", why
	if why != nil {
		u.Why = why.Error()
	}
	return u
}

// StartAnswer 除了最新的狀態，還有這次啟動了哪些 server。
type StartAnswer struct {
	State
	Started []string      `json:"started"`
	Also    []string      `json:"also"`    // 一起啟動的其他專案
	Skipped []reply.Error `json:"skipped"` // 應該要一起啟動，但是開不了的，寫了原因
}

// GroupAnswer 是改了群組、啟動或停止群組之後的回答。
type GroupAnswer struct {
	State
	ID      string        `json:"id"`
	Started []registry.At `json:"started"`
	Skipped []reply.Error `json:"skipped"` // 開不了的，寫了原因
	Kept    []Kept        `json:"kept"`    // 停止時留著的
}

// Kept 是停止群組時，因為別的群組還在用而留著的專案。
type Kept struct {
	Project string `json:"project"`
	Group   string `json:"group"`
}

// Said 是換成某一種語言的。
func (a GroupAnswer) Said(c lang.Code) any {
	a.State.State = a.State.State.Said(c)
	a.Skipped = slices.Clone(a.Skipped)
	for i, why := range a.Skipped {
		a.Skipped[i] = why.Said(c)
	}
	return a
}

// Said 是換成某一種語言的。
func (s State) Said(c lang.Code) any {
	s.State, s.Stacks = s.State.Said(c), saidStacks(s.Stacks, c)
	if s.Update.why != nil {
		s.Update.Why = lang.Say(c, s.Update.why)
	}
	return s
}

// Said 是換成某一種語言的。
func (a StartAnswer) Said(c lang.Code) any {
	a.State.State = a.State.State.Said(c)
	a.Skipped = slices.Clone(a.Skipped)
	for i, why := range a.Skipped {
		a.Skipped[i] = why.Said(c)
	}
	return a
}

// Ours 是有幾個 server 是從 DevDomain 啟動的。
func (s State) Ours() int {
	n := 0
	for _, p := range s.Projects {
		for _, c := range p.Copies {
			for _, x := range c.Servers {
				if x.Ours {
					n++
				}
			}
		}
	}
	return n
}

// Find 用名稱找專案，寫成網域也可以。
func (s State) Find(name string) (registry.ProjectState, error) {
	wanted := strings.TrimSuffix(strings.ToLower(name), ".localhost")
	i := slices.IndexFunc(s.Projects, func(p registry.ProjectState) bool { return p.Name == wanted })
	switch {
	case i >= 0:
		return s.Projects[i], nil
	case len(s.Projects) == 0:
		return registry.ProjectState{}, lang.T("尚無專案。啟動伺服器後會自動顯示")
	}
	return registry.ProjectState{}, lang.T("找不到「{name}」。目前有：{names}", name, Join(s.Projects, func(p registry.ProjectState) string { return p.Name }))
}

// URL 是網域的網址。
func (s State) URL(domain string) string { return config.SecureURL(domain, s.HTTPSPort) }

// Address 是打開某個 server 的網址。目前使用的那一份用專案的網域。
func (s State) Address(p registry.ProjectState, key string, server registry.Server) string {
	domain := p.Name + ".localhost"
	if key != p.Now {
		domain = p.Name + "-" + key + ".localhost"
	}
	if server.Label != "" {
		domain = server.Label + "." + domain
	}
	return s.URL(domain)
}

// ProjectURL 是平常打開專案的網址。每個伺服器前面都有一段時，沒有只寫專案名稱的網域，用第一個伺服器的。
func (s State) ProjectURL(p registry.ProjectState) string { return s.Address(p, p.Now, p.Main()) }

// CopyURL 是固定接到這一份的網址，切換之後也不會變。
func (s State) CopyURL(x registry.Copy, server registry.Server) string {
	if server.Label != "" {
		return s.URL(server.Label + "." + x.Domain)
	}
	return s.URL(x.Domain)
}

// Hosts 是專案用到的全部網域：平常的，和每個分支固定的。key 有寫的話，只列現在會接到那一份的。
func Hosts(p registry.ProjectState, key string) (out []string) {
	add := func(name string) {
		for _, host := range under(p, name) {
			if !slices.Contains(out, host) {
				out = append(out, host)
			}
		}
	}
	if key == "" || key == p.Now {
		add(p.Name)
	}
	if key != "" {
		add(p.Name + "-" + key)
		return out
	}
	for _, f := range p.Folders {
		add(p.Name + "-" + f.Key)
	}
	for _, c := range p.Copies {
		add(p.Name + "-" + c.Key)
	}
	return out
}

// under 是某個名稱底下，每個伺服器的網域。
func under(p registry.ProjectState, name string) []string {
	out := []string{name + ".localhost"}
	for _, label := range labels(p) {
		out = append(out, label+"."+name+".localhost")
	}
	return out
}

func labels(p registry.ProjectState) (out []string) {
	for _, s := range p.Servers {
		if s.Label != "" {
			out = append(out, s.Label)
		}
	}
	return out
}

// named 用資料夾名稱、標題或分支名稱找第一筆。找不到回傳 false。
func named[T any](items []T, name string, names func(T) (key, title, branch string)) (T, bool) {
	for _, x := range items {
		if key, title, branch := names(x); key == name || title == name || branch == name {
			return x, true
		}
	}
	var none T
	return none, false
}

// Running 用分支名稱或 worktree 名稱找一份在跑的。沒寫就是主資料夾。
func Running(p registry.ProjectState, name string) (registry.Copy, error) {
	if name == "" {
		name = "main"
	}
	if x, ok := named(p.Copies, name, func(c registry.Copy) (string, string, string) { return c.Key, c.Title, c.Branch }); ok {
		return x, nil
	}
	if len(p.Copies) == 0 {
		return registry.Copy{}, lang.T("{name}未執行", p.Name)
	}
	return registry.Copy{}, lang.T("{name}的「{what}」未執行。執行中的有：{names}", p.Name, name, Join(p.Copies, func(c registry.Copy) string { return c.Title }))
}

// Folder 用資料夾名稱或分支名稱找一份，不管有沒有在跑。
func Folder(p registry.ProjectState, name string) (registry.Folder, error) {
	if name == "" {
		name = "main"
	}
	if x, ok := named(p.Folders, name, func(f registry.Folder) (string, string, string) { return f.Key, f.Title, f.Branch }); ok {
		return x, nil
	}
	return registry.Folder{}, lang.T("{name}沒有「{what}」這個分支。可啟動的有：{names}", p.Name, name, Join(p.Folders, func(f registry.Folder) string { return f.Title }))
}

// Stuck 是前一步啟動失敗，還在等。
const Stuck = "stuck"

// At 是某一份的某個 server 現在的狀態，沒有在跑是空的。
func At(p registry.ProjectState, key, path string) registry.CopyServer {
	for _, c := range p.Copies {
		for _, s := range c.Servers {
			if c.Key == key && s.Path == path {
				return s
			}
		}
	}
	return registry.CopyServer{}
}

// Title 是專案裡某個 server 的稱呼，只有一個伺服器時就是專案的名稱。
func Title(p registry.ProjectState, path string) *lang.Text {
	if len(p.Servers) < 2 {
		return lang.Raw(p.Name)
	}
	return lang.T("{name}的{server}", p.Name, p.ServerTitle(ServerOf(p, path)))
}

// Only 找出使用者指定的 server，沒指定是空的。畫面上的稱呼、網域前面那一段、資料夾名稱都認得。
func Only(p registry.ProjectState, name string) ([]string, error) {
	if name == "" {
		return nil, nil
	}
	for _, s := range p.Servers {
		title := p.ServerTitle(s)
		if slices.Contains([]string{title.String(), title.In(lang.English), s.Label, s.Path, path.Base(s.Path)}, name) {
			return []string{s.Path}, nil
		}
	}
	return nil, lang.T("{name}沒有「{what}」這個伺服器。目前有：{names}", p.Name, name, Join(p.Servers, p.ServerTitle))
}

func ServerOf(p registry.ProjectState, path string) registry.Server {
	if i := slices.IndexFunc(p.Servers, func(s registry.Server) bool { return s.Path == path }); i >= 0 {
		return p.Servers[i]
	}
	return registry.Server{Path: path}
}

// StateOf 是某一份的某個 server 的狀態，沒有在跑是空白。
func StateOf(p registry.ProjectState, key, path string) string {
	for _, x := range p.Copies {
		for _, s := range x.Servers {
			if x.Key == key && s.Path == path {
				return s.State
			}
		}
	}
	return ""
}

// Follow 等到這幾個 server 都有結果。打得開或停掉時呼叫 each，失敗的最後一起回傳。
// look 是問最新的狀態，回傳錯誤就不等了，那之前失敗的也會回傳。
func Follow(look func() (State, error), id, key string, left []string, each func(p registry.ProjectState, path, state string)) (p registry.ProjectState, failures []registry.Failure, err error) {
	for ; ; time.Sleep(200 * time.Millisecond) {
		s, err := look()
		if err != nil {
			return p, failures, err
		}
		i := slices.IndexFunc(s.Projects, func(x registry.ProjectState) bool { return x.ID == id })
		if i < 0 {
			return p, failures, lang.T("專案已從清單移除")
		}
		p = s.Projects[i]
		left = slices.DeleteFunc(left, func(path string) bool {
			if i := slices.IndexFunc(p.Failures, func(f registry.Failure) bool { return f.Copy == key && f.Path == path }); i >= 0 {
				failures = append(failures, p.Failures[i])
				return true
			}
			now := At(p, key, path)
			state := now.State
			if now.Stuck { // 前一步失敗了，使用者處理之前不會好
				state = Stuck
			} else if state == "starting" || state == "stopping" {
				return false
			}
			each(p, path, state)
			return true
		})
		if len(left) == 0 {
			return p, failures, nil
		}
	}
}

// Headline 用一句話說哪個 server 失敗了。
func Headline(p registry.ProjectState, f registry.Failure) *lang.Text {
	server := p.ServerTitle(ServerOf(p, f.Path))
	text := lang.T("{server}啟動失敗", server)
	if f.Ran {
		text = lang.T("{server}異常停止", server)
	}
	if f.Code != 0 {
		return lang.T("{what}（結束代碼{code}）", text, f.Code)
	}
	return text
}

// LogsCommand 是看失敗的那個 server 全部 log 的指令。
func LogsCommand(p registry.ProjectState, f registry.Failure) string {
	text := "devdomain server logs " + p.Name
	if f.Copy != "main" {
		text += " " + f.Copy
	}
	if len(p.Servers) > 1 {
		text += " --only " + p.ServerTitle(ServerOf(p, f.Path)).String()
	}
	return text
}

// FixCommand 說明用指令要怎麼修。沒辦法用指令修的是 nil。
func FixCommand(e *reply.Error, name string) *lang.Text {
	switch e.Code {
	case registry.NoCommand:
		return lang.T("請使用 devdomain server edit {name}填寫啟動指令", name)
	case registry.NothingToStart:
		return lang.T("請使用 devdomain server edit {name}修改", name)
	case registry.Paused:
		return lang.T("請使用 devdomain server edit {name} auto=on 恢復", name)
	}
	return nil
}

// Join 列出每一個的名稱。
func Join[T, S any](list []T, text func(T) S) lang.Words {
	out := make(lang.Words, len(list))
	for i, x := range list {
		out[i] = text(x)
	}
	return out
}
