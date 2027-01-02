package command

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
	"devdomain/internal/term"
	"devdomain/lang"
)

// group 是 devdomain group 指令。
func (c *command) group(args []string) (err error) {
	if c.state, err = c.client.State(context.Background()); err != nil {
		return err
	}
	if len(args) == 0 {
		return c.listGroups()
	}
	action, rest := args[0], args[1:]
	if action == "set" && len(rest) > 1 {
		return c.setSteps(rest[0], rest[1:])
	}
	actions := map[string]func(registry.GroupState) error{"start": c.startGroup, "stop": c.stopGroup, "rm": c.removeGroup}
	act, ok := actions[action]
	if !ok || len(rest) != 1 {
		return term.Usage(nil)
	}
	i := slices.IndexFunc(c.state.Groups, func(g registry.GroupState) bool { return g.Name == rest[0] })
	if i < 0 {
		if len(c.state.Groups) == 0 {
			return lang.T("找不到「{name}」這個群組，目前沒有群組", rest[0])
		}
		return lang.T("找不到「{name}」這個群組。目前有：{names}", rest[0], view.Join(c.state.Groups, func(g registry.GroupState) string { return g.Name }))
	}
	return act(c.state.Groups[i])
}

func (c *command) project(id string) (registry.ProjectState, bool) {
	i := slices.IndexFunc(c.state.Projects, func(p registry.ProjectState) bool { return p.ID == id })
	if i < 0 {
		return registry.ProjectState{}, false
	}
	return c.state.Projects[i], true
}

// steps 用一行寫出順序，例如 container（infra）→ shop 的 api → shop 的 web。
func (c *command) steps(g registry.GroupState) string {
	rows := map[int]lang.Words{}
	for _, x := range g.Containers {
		rows[x.Step] = append(rows[x.Step], lang.T("container（{name}）", x.Title))
	}
	for _, m := range g.Members {
		if p, ok := c.project(m.Project); ok {
			for _, s := range p.Servers {
				rows[m.Step(s.Path)] = append(rows[m.Step(s.Path)], view.Title(p, s.Path))
			}
		}
	}
	var out []string
	for _, n := range slices.Sorted(maps.Keys(rows)) {
		out = append(out, rows[n].In(c.lang))
	}
	return strings.Join(out, " → ")
}

func (c *command) listGroups() error {
	if len(c.state.Groups) == 0 {
		c.say("尚無群組。可使用 devdomain group set 新增。")
		return nil
	}
	rows, colors := [][]string{{c.t("群組"), c.t("狀態"), c.t("啟動順序")}}, []string{term.Bold}
	for _, g := range c.state.Groups {
		state, color := c.t("○ 未執行"), term.Gray
		if g.Open {
			state, color = c.t("● 執行中"), term.Green
		}
		rows, colors = append(rows, []string{g.Name, state, c.steps(g)}), append(colors, color)
	}
	term.Colored(c.out, rows, colors, 1)
	return nil
}

// crateWord 寫在名稱前面，代表是 container 或 compose 專案。compose 專案常常跟專案同名。
const crateWord = "container:"

// setSteps 新增或修改群組，一個參數是一步，同一步用逗號分隔。
func (c *command) setSteps(name string, steps []string) error {
	g := registry.Group{Name: name}
	if i := slices.IndexFunc(c.state.Groups, func(x registry.GroupState) bool { return x.Name == name }); i >= 0 {
		g.ID = c.state.Groups[i].ID
	}
	named, whole := map[string]map[string]int{}, map[string]int{} // 專案 → 另外寫的伺服器，專案 → 其他伺服器的步驟
	var order []string
	var all *crates
	for i, step := range steps {
		for word := range strings.SplitSeq(step, ",") {
			if word = strings.TrimSpace(word); word == "" {
				continue
			}
			if name, ok := strings.CutPrefix(word, crateWord); ok {
				if all == nil {
					all = &crates{}
					if err := c.call("GET", "containers", nil, all); err != nil {
						return err
					}
				}
				n, err := c.need(all, name)
				if err != nil {
					return err
				}
				g.Containers = append(g.Containers, registry.Supply{Need: n, Step: i + 1})
				continue
			}
			server, project, split := strings.Cut(strings.TrimSuffix(word, ".localhost"), ".")
			if !split {
				server, project = "", server
			}
			p, err := c.state.Find(project)
			if err != nil {
				return err
			}
			if !slices.Contains(order, p.ID) {
				order, named[p.ID] = append(order, p.ID), map[string]int{}
			}
			if !split {
				whole[p.ID] = i + 1
				continue
			}
			paths, err := view.Only(p, server)
			if err != nil {
				return err
			}
			named[p.ID][paths[0]] = i + 1
		}
	}
	for _, id := range order {
		p, _ := c.project(id)
		if n := whole[id]; n > 0 {
			for _, s := range p.Servers {
				if named[id][s.Path] == 0 {
					named[id][s.Path] = n
				}
			}
		}
		g.Members = append(g.Members, registry.Member{Project: id, Steps: named[id]})
	}
	var got view.GroupAnswer
	if err := c.call("POST", "group", g, &got); err != nil {
		return err
	}
	c.state = got.State
	i := slices.IndexFunc(got.Groups, func(x registry.GroupState) bool { return x.ID == got.ID })
	c.say("已儲存群組{name}：{steps}", name, c.steps(got.Groups[i]))
	return nil
}

func (c *command) removeGroup(g registry.GroupState) error {
	if err := c.call("DELETE", "group/"+g.ID, nil, nil); err != nil {
		return err
	}
	c.say("已刪除群組{name}。", g.Name)
	return nil
}

func (c *command) stopGroup(g registry.GroupState) error {
	var got view.GroupAnswer
	if err := c.call("POST", "group/"+g.ID+"/stop", nil, &got); err != nil {
		return err
	}
	c.say("已停止群組{name}。", g.Name)
	for _, k := range got.Kept {
		c.say("{name}仍由{group}使用，未停止。", k.Project, k.Group)
	}
	return nil
}

// supplied 是群組裡的某一項 container 有沒有結果了。
func (c *command) supplied(group, ref string, why *[]string) bool {
	for _, g := range c.state.Groups {
		for _, x := range g.Containers {
			if g.ID != group || x.Ref() != ref {
				continue
			}
			name := lang.T("container（{name}）", x.Title)
			switch {
			case x.Wrong != "":
				*why = append(*why, c.t("container {name}啟動失敗：{why}", x.Title, x.Wrong))
			case x.Stuck:
				*why = append(*why, c.t("{name}尚未啟動，{names}啟動失敗", name, x.For))
			case x.Waiting:
				return false
			case x.State == "stopped":
				c.say("{name}已停止", name)
			default:
				c.say("已啟動{name}。", name)
			}
		}
	}
	return true
}

// startGroup 照順序啟動，等到每個都有結果。
func (c *command) startGroup(g registry.GroupState) error {
	var got view.GroupAnswer
	if err := c.call("POST", "group/"+g.ID+"/start", nil, &got); err != nil {
		return c.withFix(err)
	}
	c.state = got.State
	c.say("正在啟動{name}：{steps}", g.Name, c.steps(g))
	for _, why := range got.Skipped {
		fmt.Fprintln(c.out, lang.Say(c.lang, c.withFix(&why)))
	}
	var why []string
	for left := got.Started; ; time.Sleep(200 * time.Millisecond) {
		left = slices.DeleteFunc(left, func(at registry.At) bool {
			if at.Project == "" {
				return c.supplied(g.ID, at.Server, &why)
			}
			p, ok := c.project(at.Project)
			if !ok {
				return true
			}
			key, name := registry.CopyKey(at.Copy), view.Title(p, at.Server)
			if i := slices.IndexFunc(p.Failures, func(f registry.Failure) bool { return f.Copy == key && f.Path == at.Server }); i >= 0 {
				headline := lang.T("{server}啟動失敗", name)
				if code := p.Failures[i].Code; code != 0 {
					headline = lang.T("{server}啟動失敗（結束代碼{code}）", name, code)
				}
				why = append(why, c.explain(p, headline, p.Failures[i]))
				return true
			}
			switch now := view.At(p, key, at.Server); {
			case now.Stuck:
				why = append(why, c.t("{name}尚未啟動，{names}啟動失敗", name, now.For))
			case now.State == "running":
				c.say("{name}已就緒：{address}", name, c.state.Address(p, key, view.ServerOf(p, at.Server)))
			case now.State == "":
				c.say("{name}已停止", name)
			default:
				return false
			}
			return true
		})
		if len(left) == 0 {
			break
		}
		s, err := c.client.State(context.Background())
		if err != nil {
			return err
		}
		c.state = s
	}
	if len(why) > 0 {
		return errors.New(strings.Join(why, "\n\n"))
	}
	return nil
}
