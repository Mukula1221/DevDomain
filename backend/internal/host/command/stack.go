package command

import (
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"devdomain/internal/host/containers"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/stacks"
	"devdomain/internal/host/view"
	"devdomain/internal/host/wsl"
	"devdomain/lang"
)

// stack 找一個從檔案建立的。
func (all crates) stack(name string) (view.StackState, error) {
	i := slices.IndexFunc(all.Stacks, func(s view.StackState) bool {
		_, distro := wsl.Split(s.Engine)
		return s.Name == name || wsl.Join(s.Name, distro) == name
	})
	if i < 0 {
		return view.StackState{}, lang.T("{name}不是從檔案建立的 container", name)
	}
	return all.Stacks[i], nil
}

var valueRE = regexp.MustCompile("^([A-Z_][A-Z0-9_]*)=(.*)$")

// addStack 從 compose 檔或 Dockerfile 建立一個。大寫的參數是檔案裡的變數。
func (c *command) addStack(all crates, file string, args []string) error {
	if len(all.Engines) == 0 {
		return lang.T("docker 和 podman 都未執行")
	}
	file, err := filepath.Abs(file)
	if err != nil {
		return err
	}
	base := filepath.Base(file)
	if !stacks.IsCompose(base) && !stacks.IsDockerfile(base) {
		return lang.T("{file}不是 compose 檔或 Dockerfile", base)
	}
	s := registry.Stack{Engine: all.Engines[0], File: file, Dockerfile: stacks.IsDockerfile(base), Values: map[string]string{}}
	var rest []string
	for _, a := range args {
		if m := valueRE.FindStringSubmatch(a); m != nil {
			s.Values[m[1]] = m[2]
		} else {
			rest = append(rest, a)
		}
	}
	services := ""
	if err := fill([]param{{name: "name", set: setText(&s.Name)}, {name: "port", set: setText(&s.Ports)}, {name: "services", set: setText(&services)}, {name: "engine", set: setText(&s.Engine)}}, rest); err != nil {
		return err
	}
	if services != "" {
		s.Services = strings.Split(services, ",")
	}
	var read struct {
		Name       string
		EnvFile    bool
		Services   []containers.Service
		Dockerfile stacks.Dockerfile
	}
	if err := c.call("GET", "stacks/read?"+url.Values{"engine": {s.Engine}, "file": {file}, "folder": {filepath.Dir(file)}}.Encode(), nil, &read); err != nil {
		return err
	}
	// 沒有寫的跟畫面一樣，從檔案看出來
	if s.Name == "" {
		s.Name = read.Name
	}
	if s.Dockerfile {
		if s.Ports == "" {
			s.Ports = lang.Join(read.Dockerfile.Ports).In(lang.English)
		}
		s.EnvFile, s.Keep = read.EnvFile, strings.Join(read.Dockerfile.Keep, "\n")
	}
	var saved struct{ ID string }
	if err := c.call("POST", "stack", s, &saved); err != nil {
		return err
	}
	return c.work(view.StackState{ID: saved.ID, Name: s.Name}, "create")
}

// work 開始建立或建置，把進度印出來，等到做完。按 Ctrl+C 會停止建置。
func (c *command) work(s view.StackState, what string) error {
	if err := c.call("POST", "stack/"+s.ID+"/"+what, struct{}{}, nil); err != nil {
		return err
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	defer signal.Stop(stop)
	for shown := 0; ; {
		var all crates
		var log struct{ Text string }
		if err := c.call("GET", "containers", nil, &all); err != nil { // 先問狀態再讀 log，最後幾行才不會漏掉
			return err
		}
		if err := c.call("GET", "stack/"+s.ID+"/log", nil, &log); err != nil {
			return err
		}
		if len(log.Text) > shown {
			fmt.Fprint(c.out, log.Text[shown:])
			shown = len(log.Text)
		}
		now, err := all.stack(s.Name)
		switch {
		case err != nil:
			return err
		case now.Doing == "" && now.Wrong != "":
			return lang.T("container {name}啟動失敗：{why}", s.Name, now.Wrong)
		case now.Doing == "":
			c.say("已啟動{name}。", s.Name)
			return nil
		}
		select {
		case <-stop:
			if err := c.call("POST", "stack/"+s.ID+"/cancel", struct{}{}, nil); err != nil {
				return err
			}
			return lang.T("已停止")
		case <-time.After(500 * time.Millisecond):
		}
	}
}
