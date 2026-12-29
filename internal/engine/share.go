package engine

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"devdomain/internal/config"
	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
	"devdomain/lang"
)

// ErrNoShare 是這樣啟動的不能分享。container 建立之後不能再開 port，也看不到這台電腦在區域網路的位址。
var ErrNoShare = lang.T("這樣啟動的 DevDomain 不能用手機看。要先把 DevDomain 接上這台電腦")

// Share 把網域暫時開給同一個網路。of 是 SiteKey 或 ProjectKey，第一個是打開連結會看到的。long 空白是照設定。
func (e *Engine) Share(ctx context.Context, of []string, long, address string, c lang.Code) (l view.Link, err error) {
	conf, err := e.Store.Load()
	if err != nil {
		return l, err
	}
	host := e.Host(conf.Settings)
	if host == nil {
		return l, ErrNoShare
	}
	wait, err := config.ParseDuration(cmp.Or(strings.TrimSpace(long), conf.Settings.ShareFor))
	if err != nil {
		return l, err
	}
	r := view.ShareRequest{For: wait, Address: cmp.Or(address, conf.Settings.ShareAddress)}
	if len(of) > 0 {
		r.Of = of[0]
	}
	if r.Domains, err = e.shareable(ctx, conf, host, of); err != nil {
		return l, err
	}
	return l, host.In(c).Call(ctx, http.MethodPost, "share", r, &l)
}

// shareable 找出要一起分享的網域。萬用網域不知道要打開哪一個，不算。
func (e *Engine) shareable(ctx context.Context, conf config.Config, host *control.Client, of []string) (out []view.ShareDomain, err error) {
	var state *view.State
	look := func() error {
		if state != nil {
			return nil
		}
		s, err := host.State(ctx)
		state = &s
		return err
	}
	now := func(id string) ([]string, error) {
		if err := look(); err != nil {
			return nil, err
		}
		i := slices.IndexFunc(state.Projects, func(p registry.ProjectState) bool { return p.ID == id })
		if i < 0 {
			return nil, lang.T("專案從清單移除了")
		}
		return view.Now(state.Projects[i]), nil
	}
	for _, key := range of {
		if domain, ok := strings.CutPrefix(key, view.ContainerKey); ok {
			if err := look(); err != nil {
				return nil, err
			}
			hosts := state.Together(domain)
			if hosts == nil {
				return nil, ErrGone
			}
			for _, h := range hosts {
				out = append(out, view.ShareDomain{Host: h})
			}
			continue
		}
		project, id := view.Told(key)
		if project == "" {
			i := slices.IndexFunc(conf.Sites, func(s config.Site) bool { return s.ID == id })
			if i < 0 {
				return nil, ErrGone
			}
			s := conf.Sites[i]
			port := 0
			if s.Options.HTTPS == config.HTTPSOff {
				port = e.HTTPPort
			}
			for _, d := range s.Domains {
				if !strings.HasPrefix(d, "*") {
					out = append(out, view.ShareDomain{Host: d, HTTP: port})
				}
			}
			if s.Type != config.TypeProject {
				continue
			}
			project = s.Project // 頁面會用到後端的網域
		}
		hosts, err := now(project)
		if err != nil {
			return nil, err
		}
		for _, h := range hosts {
			out = append(out, view.ShareDomain{Host: h})
		}
	}
	if len(out) == 0 {
		return nil, lang.T("萬用網域不能分享，不知道要打開哪一個")
	}
	return out, nil
}

// unshare 停止分享刪掉的網域。背景程式沒有在跑時，本來就沒有在分享。
func (e *Engine) unshare(ctx context.Context, old, next config.Config) {
	host := e.Host(next.Settings)
	if host == nil {
		return
	}
	for _, s := range old.Sites {
		if next.SiteIndex(s.ID) < 0 {
			ctx, cancel := context.WithTimeout(ctx, edgeLimit)
			host.Call(ctx, http.MethodDelete, "share?"+url.Values{"of": {SiteKey(s.ID)}}.Encode(), nil, nil)
			cancel()
		}
	}
}
