package command

import (
	"context"
	"errors"
	"time"

	"devdomain/internal/host/control"
	"devdomain/internal/host/upgrade"
	"devdomain/internal/release"
	"devdomain/internal/semver"
	"devdomain/internal/term"
	"devdomain/lang"
)

// 換上新版時 devdomain-host 會不見一下。等這麼久還沒回來，就是沒有開起來。
const backLimit = 45 * time.Minute

// upgrade 更新 DevDomain 自己。
func (c *command) upgrade(args []string) error {
	check, yes := false, false
	for _, x := range args {
		switch x {
		case "--check":
			check = true
		case "--yes", "-y":
			yes = true
		default:
			return term.Usage(nil)
		}
	}
	source, err := release.From(c.options.Proxy, c.options.Releases)
	if err != nil {
		return err
	}
	ctx := context.Background()
	m, err := source.Latest(ctx)
	if err != nil {
		return err
	}
	if !semver.Newer(m.Version, c.options.Version) {
		c.say("DevDomain {version}已經是最新的。", c.options.Version)
		return nil
	}
	c.say("有新版 DevDomain {latest}，目前是{current}。更新內容：{url}", m.Version, c.options.Version, source.PageURL(m.Version))
	if check {
		return nil
	}
	s, err := c.client.State(ctx)
	if err != nil {
		return err
	}
	question := c.t("要更新嗎？網域會中斷幾秒。")
	if n := s.Ours(); n > 0 {
		question = c.t("要更新嗎？網域會中斷幾秒，從 DevDomain 啟動的{n}個伺服器會重新啟動。", n)
	}
	if !yes && !term.Confirm(c.in, c.out, question) {
		return lang.T("沒有更新")
	}
	if err := c.call("POST", "update", map[string]string{"version": m.Version}, nil); err != nil {
		return err
	}
	return c.follow(m.Version)
}

// follow 說明做到哪一步，等到新版的 devdomain-host 說結果。
func (c *command) follow(version string) error {
	told := ""
	tell := func(step string) {
		if step == told {
			return
		}
		told = step
		switch step {
		case upgrade.Downloading:
			c.say("正在下載 DevDomain {version}", version)
		case upgrade.Pulling:
			c.say("正在下載 image，大約一分鐘")
		case upgrade.Switching:
			c.say("正在換上新版")
		}
	}
	for end := time.Now().Add(backLimit); time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
		s, err := c.client.State(context.Background())
		if errors.Is(err, control.ErrDown) {
			continue // 正在換成新的
		}
		if err != nil {
			return err
		}
		switch s.Update.Step {
		case upgrade.Done:
			c.say("已經更新到 {version}。", version)
			return nil
		case upgrade.Failed:
			return lang.T("更新沒有成功，還在用 {version}。{why}", s.Version, lang.Raw(s.Update.Why))
		}
		tell(s.Update.Step)
	}
	return lang.T("等太久了，看不到更新的結果。過程寫在 {file}", c.options.Path("update/update.log"))
}
