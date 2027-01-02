package engine

import (
	"context"
	"errors"
	"slices"

	"devdomain/internal/config"
)

// 下面這些只看填的對不對，不會套用也不會存。規則跟儲存時是同一份。
// Caddy 的語法、port 有沒有被佔用要執行別的程式才知道，儲存時才看。

func (e *Engine) try(edit func(*config.Config) error) error {
	c, err := e.Store.Load()
	if err != nil {
		return err
	}
	next := c.Clone()
	if err := edit(&next); err != nil {
		return err
	}
	config.Normalize(&next)
	if ps := append(config.Validate(next, e.ports()), e.ownPort(next)...); len(ps) > 0 {
		return ps
	}
	return nil
}

// trying 是 x 換上去之後的設定。編號空白是新增，問題也標在空白的編號上，跟表單的一樣。
func trying[T any](e *Engine, kind savable[T], x T) error {
	id, _ := kind.mark(&x)
	adding := *id == ""
	if adding {
		*id = config.NewID()
	}
	err := e.try(func(c *config.Config) error {
		list := kind.list(c)
		if !adding {
			i := kind.find(*list, *id)
			if i < 0 {
				return kind.gone
			}
			*list = slices.Delete(*list, i, i+1)
		}
		*list = append(*list, x) // 跟別的重複時，問題會標在後面那一筆
		return nil
	})
	return only(err, *id, adding)
}

// only 留下這一筆的問題。別的本來就有問題時，不是現在填的人造成的。
func only(err error, id string, adding bool) error {
	var ps config.Problems
	if !errors.As(err, &ps) {
		return err
	}
	var mine config.Problems
	for _, p := range ps {
		if p.Site != id {
			continue
		}
		if adding {
			p.Site = ""
		}
		mine = append(mine, p)
	}
	if len(mine) == 0 {
		return nil
	}
	return mine
}

func (e *Engine) CheckSite(in SiteInput) error {
	site := in.Site
	if in.Password != "" {
		site.Options.PasswordHash = "new" // 真的儲存時才算
	}
	return trying(e, e.siteEntry(), site)
}

func (e *Engine) CheckForward(f config.Forward) error { return trying(e, e.forwardEntry(), f) }

func (e *Engine) CheckSettings(s config.Settings) error {
	return only(e.try(func(c *config.Config) error {
		s.Unmask(c.Settings)
		c.Settings = s
		return nil
	}), "", false)
}

func (e *Engine) CheckBench(in BenchInput) error {
	c, err := e.Store.Load()
	if err != nil {
		return err
	}
	_, err = e.planBench(c, in)
	var ps config.Problems
	if errors.As(err, &ps) {
		return ps
	}
	return nil // 還沒有憑證這種，開始時才說
}

func (e *Engine) CheckIssue(ctx context.Context, names []string, lifetime string) error {
	_, _, err := e.issuable(ctx, names, lifetime)
	return err
}
