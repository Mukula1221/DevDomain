package cli

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"devdomain/internal/caddy"
	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/hostaddr"
	"devdomain/internal/term"
	"devdomain/lang"
)

// adjust 改一個目標：off 是先不用，on 是恢復，數字是比重。
func adjust(s *config.Share, how string) error {
	switch how {
	case "off", "on":
		s.Off = how == "off"
		return nil
	}
	n, err := strconv.Atoi(how)
	if err != nil {
		return lang.T("「{what}」要寫成比重、on 或 off", how)
	}
	s.Weight = n
	return nil
}

// sharesText 寫成「localhost:5173=3,localhost:5174=off」，照著貼回來就讀得懂。
func sharesText(all map[string]config.Share) string {
	var parts []string
	for _, target := range slices.Sorted(maps.Keys(all)) {
		if n := all[target].Weight; n > 1 {
			parts = append(parts, fmt.Sprintf("%s=%d", target, n))
		}
		if all[target].Off {
			parts = append(parts, target+"=off")
		}
	}
	return strings.Join(parts, ",")
}

func parseShares(raw string) (map[string]config.Share, error) {
	out := map[string]config.Share{}
	for part := range strings.SplitSeq(raw, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		i := strings.LastIndex(part, "=")
		if i < 0 {
			return nil, lang.T("「{what}」要寫成 目標=比重 或 目標=off", part)
		}
		t, err := config.ParseTarget(part[:i])
		if err != nil {
			return nil, err
		}
		s, ok := out[t.String()]
		if !ok {
			s.Weight = 1
		}
		if err := adjust(&s, part[i+1:]); err != nil {
			return nil, err
		}
		out[t.String()] = s
	}
	return out, nil
}

// target 列出網域的每個目標，或改其中一個。路徑規則裡用到同一個目標的也一起改。
func (a *App) target(ctx context.Context, args []string) error {
	if len(args) != 1 && len(args) != 3 {
		return term.Usage(nil)
	}
	s, err := a.find(args[0])
	if err != nil {
		return err
	}
	if len(args) == 1 {
		return a.showTargets(ctx, s)
	}
	t, err := config.ParseTarget(args[1])
	if err != nil {
		return err
	}
	name, have, found := t.String(), []string{}, false
	for _, x := range s.Actions() {
		if x.Type != config.TypeProxy {
			continue
		}
		have = append(have, x.Targets...)
		if !slices.Contains(x.Targets, name) {
			continue
		}
		found = true
		share := x.Share(name)
		if err := adjust(&share, args[2]); err != nil {
			return err
		}
		x.Shares = maps.Clone(x.Shares)
		if x.Shares == nil {
			x.Shares = map[string]config.Share{}
		}
		x.Shares[name] = share
	}
	if !found {
		return lang.T("{title} 沒有{target}這個目標。目前有：{targets}", s.Title(), name, lang.Join(slices.Compact(have)))
	}
	if _, err := a.Engine.SaveSite(ctx, engine.SiteInput{Site: s}); err != nil {
		return err
	}
	switch args[2] {
	case "off":
		a.say("{target}先不用，請求會送到其他目標。", name)
	case "on":
		a.say("{target}恢復使用。", name)
	default:
		a.say("{target}的比重改成{weight}。", name, args[2])
	}
	return nil
}

func (a *App) showTargets(ctx context.Context, s config.Site) error {
	one := config.Config{Settings: a.settingsOrDefault(), Sites: []config.Site{s}}
	reach := a.Engine.Reach(ctx, one)
	now, err := a.Engine.Targets(ctx, one)
	if err != nil {
		return err
	}
	rows, colors := [][]string{{a.t("狀態"), a.t("目標"), a.t("比重"), a.t("處理中")}}, []string{term.Bold}
	for i, x := range s.Actions() {
		if x.Type != config.TypeProxy {
			continue
		}
		if i > 0 {
			rows, colors = append(rows, []string{"", ruleText(s.Rules[i-1]), "", ""}), append(colors, term.Gray)
		}
		weighted := s.Options.Balance == "round_robin" && len(x.Targets) > 1
		for _, t := range x.Targets {
			state, color := targetState(x.Share(t), reach[t], now[s.ID][t])
			weight, active := "", ""
			if weighted {
				weight = strconv.Itoa(x.Share(t).Weight)
			}
			if live, ok := now[s.ID][t]; ok {
				active = strconv.Itoa(live.Active)
			}
			rows, colors = append(rows, []string{state.In(a.Lang), t, weight, active}), append(colors, color)
		}
	}
	if len(rows) == 1 {
		return lang.T("{title} 沒有接到伺服器，沒有目標可以看", s.Title())
	}
	paint := term.Painter(a.Out)
	term.Table(a.Out, rows, func(row, col int, s string) string {
		if row == 0 || col == 0 {
			return paint(colors[row], s)
		}
		return s
	})
	return nil
}

func targetState(share config.Share, reach string, now caddy.Target) (*lang.Text, string) {
	switch {
	case share.Off:
		return lang.T("○ 先不用"), term.Gray
	case reach != hostaddr.Reachable:
		return lang.T("○ 沒有回應"), term.Gray
	case now.Skipped:
		return lang.T("◌ 壞掉，先跳過"), term.Yellow
	}
	return lang.T("● 正常"), term.Green
}

// parseWhen 讀「header X-Version is 2」。方法可以只寫「method GET POST」。
func parseWhen(raw string) (config.Condition, error) {
	words := strings.Fields(raw)
	bad := lang.T("「{what}」要寫成 header X-Version is 2 這樣", raw)
	if len(words) < 2 || !slices.Contains(config.Kinds, words[0]) {
		return config.Condition{}, bad
	}
	c := config.Condition{Kind: words[0], Op: config.OpIs}
	rest := words[1:]
	if c.Kind != config.KindMethod {
		c.Name, rest = rest[0], rest[1:]
		if len(rest) == 0 {
			return config.Condition{}, bad
		}
	}
	if slices.Contains(config.Ops, rest[0]) {
		c.Op, rest = rest[0], rest[1:]
	} else if c.Kind != config.KindMethod {
		return config.Condition{}, bad
	}
	c.Value = strings.Join(rest, " ")
	return c, nil
}

// ruleText 是一條規則的路徑和條件，條件的寫法跟 --when 一樣。
func ruleText(r config.Rule) string {
	parts := []string{r.Path}
	if r.Exact {
		parts = append(parts, "--exact")
	}
	for _, c := range r.When {
		parts = append(parts, "["+strings.Join(strings.Fields(c.Kind+" "+c.Name+" "+c.Op+" "+c.Value), " ")+"]")
	}
	return strings.Join(parts, " ")
}
