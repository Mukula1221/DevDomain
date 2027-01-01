// Package alerts 把出事的消息送到 Slack、Microsoft Teams、Discord，或使用者自己的網址。
package alerts

import (
	"cmp"
	"slices"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/events"
)

// Item 是通知裡的一件事。
type Item struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"` // 設定裡的那幾種，例如 crash
	Text    string    `json:"text"`
	Count   int       `json:"count"` // 發生了幾次
	Project string    `json:"project,omitempty"`
	Site    string    `json:"site,omitempty"`
}

// KindOf 是這件事屬於設定裡的哪一種，不用通知的是空白。通知送不出去也是空白，不然會沒完沒了。
func KindOf(e events.Entry) string {
	stopped := e.Kind == events.Crashed || e.Kind == events.Failed
	switch {
	case e.Kind == events.Down:
		return config.AlertDown
	case e.Kind == events.Up:
		return config.AlertUp
	case e.Kind == events.Disk:
		return config.AlertDisk
	case stopped && e.Project == "": // 伺服器一定有專案
		return config.AlertCaddy
	case e.Kind == events.Crashed:
		return config.AlertCrash
	case e.Kind == events.Failed:
		return config.AlertFail
	}
	return ""
}

// Gather 把短時間內一直發生的一樣的事合起來。
type Gather struct {
	groups map[same]*group
}

type same struct{ kind, project, site, text string }

type group struct {
	until time.Time // 這之前再發生就先數著
	Item            // 還沒送出去的，Count 是 0 代表沒有
}

// Add 記下新的事。
func (g *Gather) Add(e events.Entry) {
	if g.groups == nil {
		g.groups = map[same]*group{}
	}
	item := Item{At: e.At, Kind: KindOf(e), Text: e.Text, Project: e.Project, Site: e.Site}
	key := same{item.Kind, item.Project, item.Site, item.Text}
	if g.groups[key] == nil {
		g.groups[key] = &group{}
	}
	item.Count = g.groups[key].Count + 1
	g.groups[key].Item = item
}

// Due 拿走現在要送的：第一次發生的，和數到時間到了的。every 是一樣的事多久合成一則。
func (g *Gather) Due(now time.Time, every time.Duration) (out []Item) {
	for key, x := range g.groups {
		switch {
		case now.Before(x.until):
		case x.Count == 0:
			delete(g.groups, key)
		default:
			out = append(out, x.Item)
			x.Item, x.until = Item{}, now.Add(every)
		}
	}
	slices.SortFunc(out, func(a, b Item) int { return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.Text, b.Text)) })
	return out
}
