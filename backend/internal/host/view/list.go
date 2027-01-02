package view

import "devdomain/lang"

// 這個檔案是 devdomain server --json 的格式，AI 看到的也是這一份。別人的腳本會讀，欄位只能加，不能改名。

type Project struct {
	Name      string      `json:"name"`
	Note      string      `json:"note,omitempty"` // 使用者寫的說明
	Folder    string      `json:"folder"`
	URL       string      `json:"url"`
	Now       string      `json:"now"`       // url 現在接到哪一份
	Paused    bool        `json:"paused"`    // 使用者暫停了，網域和啟動都不能用
	Copies    []Copy      `json:"copies"`    // 在跑的每一份
	Startable []Startable `json:"startable"` // 可以啟動的每一份，不管有沒有在跑
	Failures  []Failure   `json:"failures"`
}

type Copy struct {
	Name    string   `json:"name"` // 主資料夾是 main
	Branch  string   `json:"branch"`
	URL     string   `json:"url"` // 固定接到這一份的網址
	Servers []Server `json:"servers"`
}

type Server struct {
	Name  string `json:"name"`
	State string `json:"state"`
	Port  int    `json:"port"` // 還在啟動時是 0
	URL   string `json:"url"`
	Ours  bool   `json:"ours"` // 從 DevDomain 啟動的，才看得到 log
}

type Startable struct {
	Name   string `json:"name"`
	Branch string `json:"branch"`
}

// Failure 是從 DevDomain 啟動，但是失敗或自己停掉的 server。
type Failure struct {
	Copy   string   `json:"copy"`
	Server string   `json:"server"`
	Reason string   `json:"reason"`
	Lines  []string `json:"lines"` // 最後印出來的幾行
}

// Container 是 docker 或 podman 開的一個網站。
type Container struct {
	Name    string `json:"name"`
	Image   string `json:"image"`
	URL     string `json:"url"` // 空白是沒有網域
	Port    int    `json:"port"`
	Running bool   `json:"running"`
	Note    string `json:"note,omitempty"` // 為什麼沒有網域，或跟平常的不一樣
}

// Containers 是全部的 container 和它們的網址。
func Containers(s State) []Container {
	out := []Container{}
	for _, c := range s.Containers {
		one := Container{Name: c.Name, Image: c.Image, Port: c.Port, Running: c.Running, Note: c.Note}
		if c.Domain != "" {
			one.URL = s.URL(c.Domain)
		}
		out = append(out, one)
	}
	return out
}

// List 整理出每個專案、每一份、每個 server 的網址和狀態。
func List(s State, c lang.Code) []Project {
	out := []Project{}
	for _, p := range s.Projects {
		project := Project{Name: p.Name, Note: p.Note, Folder: p.Folder, URL: s.ProjectURL(p), Now: p.Now, Paused: p.Off, Copies: []Copy{}, Startable: []Startable{}, Failures: []Failure{}}
		for _, x := range p.Copies {
			copy := Copy{x.Key, x.Branch, s.CopyURL(x, p.Main()), []Server{}}
			for _, one := range x.Servers {
				server := ServerOf(p, one.Path)
				listed := Server{p.ServerTitle(server).In(c), one.State, 0, s.CopyURL(x, server), one.Ours}
				if len(one.Ports) > 0 {
					listed.Port = one.Ports[0]
				}
				copy.Servers = append(copy.Servers, listed)
			}
			project.Copies = append(project.Copies, copy)
		}
		for _, f := range p.Folders {
			project.Startable = append(project.Startable, Startable{f.Key, f.Branch})
		}
		for _, f := range p.Failures {
			project.Failures = append(project.Failures, Failure{f.Copy, p.ServerTitle(ServerOf(p, f.Path)).In(c), Headline(p, f).In(c), append([]string{}, f.Lines...)})
		}
		out = append(out, project)
	}
	return out
}
