// Package plantext 把匯入別的設定檔看出來的結果寫成幾行文字，測試比較好比對。只給測試使用。
package plantext

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"devdomain/internal/config"
	"devdomain/internal/moving"
	"devdomain/lang"
)

// Want 比對結果。每個網域一行，跟預設不一樣的選項和規則縮排在下面，沒有加進來的寫「行數：原因」。
func Want(t *testing.T, plan moving.Plan, err error, want string) {
	t.Helper()
	lines := strings.Split(strings.Trim(want, "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimPrefix(l, "\t\t")
	}
	want = strings.TrimSpace(strings.Join(lines, "\n"))
	got := ""
	if err != nil {
		got = "錯誤：" + err.Error()
	} else {
		got = text(plan)
	}
	if got != want {
		t.Errorf("得到\n%s\n\n要是\n%s", got, want)
	}
}

func text(plan moving.Plan) string {
	var b strings.Builder
	left := func(all []moving.Left) {
		for _, l := range all {
			fmt.Fprintf(&b, "  %d：%s\n", l.Line, l.Why)
		}
	}
	plan = plan.Said(lang.Source)
	for _, f := range plan.Sites {
		c := config.Default()
		c.Sites = []config.Site{f.Site}
		config.Normalize(&c)
		s := c.Sites[0]
		fmt.Fprintf(&b, "%s %s\n", strings.Join(s.Domains, " "), action(s.Action))
		for _, r := range s.Rules {
			sent := ""
			switch {
			case r.StripPrefix:
				sent = " 去掉"
			case r.Rewrite != "":
				sent = " 換成 " + r.Rewrite
			}
			for _, w := range r.When {
				sent += fmt.Sprintf(" [%s]", strings.Join(strings.Fields(w.Kind+" "+w.Name+" "+w.Op+" "+w.Value), " "))
			}
			fmt.Fprintf(&b, "  %s%s%s %s\n", map[bool]string{true: "= "}[r.Exact], r.Path, sent, action(r.Action))
		}
		now, usual := reflect.ValueOf(s.Options), reflect.ValueOf(config.DefaultOptions())
		for i := range now.NumField() {
			if a := now.Field(i).Interface(); !reflect.DeepEqual(a, usual.Field(i).Interface()) {
				v, _ := json.Marshal(a)
				fmt.Fprintf(&b, "  %s=%s\n", now.Type().Field(i).Tag.Get("json"), v)
			}
		}
		waits := s.Options.Username != "" && s.Options.PasswordHash == ""
		if ps := config.Validate(c, config.Ports{HTTP: 80, HTTPS: 443}); len(ps) > 0 && !(waits && len(ps) == 1) {
			fmt.Fprintf(&b, "  不能用：%s\n", ps)
		}
		left(f.Left)
	}
	if len(plan.Left) > 0 {
		b.WriteString("其他\n")
		left(plan.Left)
	}
	return strings.TrimSpace(b.String())
}

func action(a config.Action) string {
	yes := func(on bool, text string) string { return map[bool]string{true: text}[on] }
	to := func() string {
		out := []string{}
		for _, t := range a.Targets {
			if s := a.Share(t); s != (config.Share{Weight: 1}) {
				t += fmt.Sprintf("(%d%s)", s.Weight, yes(s.Off, " 先不用"))
			}
			out = append(out, t)
		}
		return strings.Join(out, " ")
	}
	switch a.Type {
	case config.TypeFiles:
		return "資料夾 " + a.Folder + yes(a.SPA, " SPA") + yes(a.Browse, " 列出檔案")
	case config.TypePHP:
		return fmt.Sprintf("PHP %s %s（%s）", to(), a.Folder, a.PHPRoot)
	case config.TypeRedirect:
		return fmt.Sprintf("轉到 %s %d %v", a.RedirectTo, a.RedirectCode, a.KeepPath)
	case config.TypeRespond:
		return fmt.Sprintf("回 %d %q %s", a.Status, a.Body, a.ContentType)
	}
	return a.Scheme + " " + to()
}
