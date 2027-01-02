package host

import (
	"net/http"
	"slices"
	"strings"

	"devdomain/internal/events"
	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/share"
	"devdomain/internal/host/view"
	"devdomain/internal/reply"
	"devdomain/lang"
)

// openShares 準備分享給手機看。沒有人按「開始分享」之前，不會開任何 port。
func (a *agent) openShares() {
	domains, devices := a.registry.ShareLimits()
	a.shares = share.New(share.Options{
		MaxDomains: domains,
		MaxDevices: devices,
		HTTPSPort:  a.o.HTTPSPort,
		Addresses:  a.lan,
		Rewrites:   a.registry.Rewrites,
		Speaks:     a.gate.Speaks,
		Ended:      func(x view.Share) { a.shared(events.Self, x, lang.T("{name}的分享已到期", x.Host)) },
	})
}

// lan 是手機連得到的位址。測試時只開在這台電腦，不能真的開給別人看。
func (a *agent) lan() []view.Address {
	if a.o.Only != "" {
		return []view.Address{{IP: "127.0.0.1"}}
	}
	return share.Addresses()
}

// shared 記一件跟分享有關的事。不能寫網址，事件可以匯出。
func (a *agent) shared(by string, x view.Share, say *lang.Text) {
	project, site := view.Told(x.Of)
	a.diary.note(by, events.Event{Kind: events.Shared, Project: project, Site: site, Say: say})
}

// unshare 關掉不符合的，每一個都記下來。
func (a *agent) unshare(by string, keep func(view.Share) bool) {
	for _, x := range a.shares.Keep(keep) {
		a.shared(by, x, lang.T("停止分享{name}", x.Host))
	}
}

// unshareGone 停止分享已經不在清單上的 container，畫面上沒有地方可以關了。
func (a *agent) unshareGone() {
	a.unshare(events.Self, func(x view.Share) bool {
		domain, ok := strings.CutPrefix(x.Of, view.ContainerKey)
		return !ok || slices.ContainsFunc(a.registry.State().Containers, func(c registry.Container) bool { return c.Domain == domain })
	})
}

func (a *agent) serveShares(answer func(pattern string, h func(r *http.Request) (any, error)), handle func(pattern string, h func(r *http.Request) error)) {
	const path = control.Path + "share"
	answer("GET "+path, func(*http.Request) (any, error) {
		return view.Sharing{Addresses: a.lan(), Shares: a.shares.List()}, nil
	})
	answer("POST "+path, func(r *http.Request) (any, error) {
		var b view.ShareRequest
		if err := reply.Read(r, &b); err != nil {
			return nil, err
		}
		for _, d := range b.Domains {
			if d.HTTP != 0 && (d.HTTP == a.o.UIPort || d.HTTP == a.o.Port) { // 不能借這裡連到管理畫面
				return nil, refused(lang.T("無法分享{domain}", d.Host))
			}
		}
		l, err := a.shares.Start(b)
		if err != nil {
			return nil, refused(err)
		}
		a.shared(control.ByWho(r), l.Share, lang.T("開始分享{name}", l.Host))
		return l, nil
	})
	answer("GET "+path+"/{id}", func(r *http.Request) (any, error) {
		l, err := a.shares.Link(r.PathValue("id"))
		if err != nil {
			return nil, reply.Because(http.StatusNotFound, err)
		}
		return l, nil
	})
	handle("DELETE "+path+"/{id}", func(r *http.Request) error {
		id := r.PathValue("id")
		a.unshare(control.ByWho(r), func(x view.Share) bool { return x.ID != id })
		return nil
	})
	// of 是哪個專案或網域，空白是全部
	handle("DELETE "+path, func(r *http.Request) error {
		of := r.URL.Query().Get("of")
		a.unshare(control.ByWho(r), func(x view.Share) bool { return of != "" && x.Of != of })
		return nil
	})
}
