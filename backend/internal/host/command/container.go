package command

import (
	"context"
	"fmt"
	"net/url"
	"slices"

	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
	"devdomain/internal/host/wsl"
	"devdomain/internal/term"
	"devdomain/lang"
)

type crates struct {
	Containers []registry.Crate
	Engines    []string
	Asleep     []string
	Stacks     []view.StackState
}

// callOf 是指令裡的稱呼，在 WSL 裡的後面寫是哪一個。
func callOf(x registry.Crate) string {
	_, distro := wsl.Split(x.Engine)
	return wsl.Join(x.Name, distro)
}

// container 是 devdomain container 指令。
func (c *command) container(args []string) error {
	var all crates
	if err := c.call("GET", "containers", nil, &all); err != nil {
		return err
	}
	if len(args) == 0 {
		return c.listContainers(all)
	}
	if args[0] == "add" && len(args) > 1 {
		return c.addStack(all, args[1], args[2:])
	}
	if args[0] == "build" && len(args) == 2 {
		s, err := all.stack(args[1])
		if err != nil {
			return err
		}
		return c.work(s, "build")
	}
	if len(args) != 2 || !slices.Contains([]string{"start", "stop", "restart", "logs", "rm"}, args[0]) {
		return term.Usage(nil)
	}
	action, name := args[0], args[1]
	x, err := c.find(&all, name)
	if s, missing := all.stack(name); err != nil && missing == nil && action == "start" { // 還沒建立，或已經刪掉
		return c.work(s, "create")
	}
	if err != nil {
		return err
	}
	if action == "logs" {
		var got struct{ Text string }
		if err := c.call("GET", "container/log?"+url.Values{"engine": {x.Engine}, "name": {x.Name}}.Encode(), nil, &got); err != nil {
			return err
		}
		fmt.Fprint(c.out, got.Text)
		return nil
	}
	if action == "rm" {
		if err := c.call("POST", "container/remove", registry.Need{Engine: x.Engine, Name: x.Name}, nil); err != nil {
			return err
		}
		c.say("已刪除{name}，volume 仍保留。", name)
		return nil
	}
	if err := c.client.Call(context.Background(), "POST", "container/"+action, registry.Need{Engine: x.Engine, Name: x.Name}, nil); err != nil {
		return err
	}
	switch action {
	case "start":
		c.say("已啟動{name}。", name)
	case "stop":
		c.say("已停止{name}。", name)
	default:
		c.say("已重新啟動{name}。", name)
	}
	return nil
}

// find 找一個 container。寫明在哪個 WSL 裡、那個還關著的話，打開來找。
func (c *command) find(all *crates, name string) (registry.Crate, error) {
	x, err := all.find(name)
	_, distro := wsl.Split(name)
	if err == nil || !slices.Contains(all.Asleep, distro) {
		return x, err
	}
	if err := c.call("GET", "containers?"+url.Values{"wake": {distro}}.Encode(), nil, all); err != nil {
		return x, err
	}
	return all.find(name)
}

func (all crates) find(name string) (registry.Crate, error) {
	i := slices.IndexFunc(all.Containers, func(x registry.Crate) bool { return callOf(x) == name })
	if i < 0 { // 只有一個叫這個名稱的話，不寫在哪裡也可以
		i = slices.IndexFunc(all.Containers, func(x registry.Crate) bool { return x.Name == name })
	}
	if i < 0 {
		return registry.Crate{}, lang.T("找不到 container {name}", name)
	}
	return all.Containers[i], nil
}

func (c *command) listContainers(all crates) error {
	for _, distro := range all.Asleep {
		c.say("WSL {name}未執行，未列出其中的 container。", distro)
	}
	if len(all.Engines) == 0 {
		if len(all.Asleep) > 0 {
			return nil
		}
		return lang.T("docker 和 podman 都未執行")
	}
	if len(all.Containers)+len(all.Stacks) == 0 {
		c.say("尚無 container。")
		return nil
	}
	rows, colors := [][]string{{"container", c.t("狀態"), "image", "port"}}, []string{term.Bold}
	for _, x := range all.Containers {
		state, color := c.t("○ 未執行"), term.Gray
		switch x.State {
		case "running":
			state, color = c.t("● 執行中"), term.Green
		case "starting":
			state = c.t("啟動中")
		case "unhealthy":
			state = c.t("健康檢查未通過")
		}
		rows, colors = append(rows, []string{callOf(x), state, x.Image, lang.Join(x.Ports).In(c.lang)}), append(colors, color)
	}
	for _, s := range all.Stacks {
		if !slices.ContainsFunc(all.Containers, func(x registry.Crate) bool { return x.Engine == s.Engine && x.Project == s.Name }) {
			_, distro := wsl.Split(s.Engine)
			rows, colors = append(rows, []string{wsl.Join(s.Name, distro), c.t("○ 尚未建立"), "", ""}), append(colors, term.Gray)
		}
	}
	term.Colored(c.out, rows, colors, 1)
	return nil
}

// need 看懂群組步驟裡的 container:名稱。先找整個 compose 專案，再找單獨一個。
func (c *command) need(all *crates, name string) (registry.Need, error) {
	_, distro := wsl.Split(name)
	whole := func(engine, project string) bool {
		_, d := wsl.Split(engine)
		return project != "" && (wsl.Join(project, d) == name || project == name)
	}
	x, err := c.find(all, name)
	if err != nil && distro != "" { // 打開之後可能只有 compose 專案叫這個名稱
		err = nil
	}
	if i := slices.IndexFunc(all.Containers, func(x registry.Crate) bool { return !x.Own && whole(x.Engine, x.Project) }); i >= 0 {
		first := all.Containers[i]
		return registry.Need{Engine: first.Engine, File: first.File, Project: first.Project}, nil
	}
	if i := slices.IndexFunc(all.Stacks, func(s view.StackState) bool { return whole(s.Engine, s.Name) }); i >= 0 {
		s := all.Stacks[i]
		return registry.Need{Engine: s.Engine, File: s.File, Project: s.Name}, nil
	}
	if err == nil && x.Name == "" {
		err = lang.T("找不到 container {name}", name)
	}
	return registry.Need{Engine: x.Engine, Name: x.Name, File: x.File, Project: x.Project, Service: x.Service}, err
}
