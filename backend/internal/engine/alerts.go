package engine

import (
	"cmp"
	"context"
	"net"
	"slices"
	"strconv"
	"time"

	"devdomain/internal/alerts"
	"devdomain/internal/caddy"
	"devdomain/internal/config"
	"devdomain/internal/events"
	"devdomain/internal/hostaddr"
	"devdomain/lang"
)

const (
	alertLook  = 5 * time.Second  // 多久看一次有沒有新的事件
	targetLook = 10 * time.Second // Caddy 每 10 秒才更新一次目標的狀態，更常看也一樣
	alertMost  = 200              // 一次最多看幾件新的事件
	alertRest  = time.Minute      // 重試最多隔多久
)

// alertWait 是第一次重試之前等多久，之後每次是 4 倍。
var alertWait = 2 * time.Second

// dialComputer 連到使用者電腦的某個 port。
func (e *Engine) dialComputer(ctx context.Context, port int) (net.Conn, error) {
	s := e.settings()
	if host := e.Host(s); host != nil { // 只開在 127.0.0.1 的也連得到
		return host.Tunnel(ctx, port)
	}
	addr, _ := e.HostAddress(s)
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(addr, strconv.Itoa(port)))
	if err != nil {
		return nil, lang.T("{targets}沒有回應", net.JoinHostPort("localhost", strconv.Itoa(port)))
	}
	return conn, nil
}

func (e *Engine) alertSender() alerts.Sender {
	return alerts.Sender{HTTP: e.Releases.HTTP, Computer: e.dialComputer}
}

// TestAlert 送一則測試。address 可以是給網頁看的那個記號，代表用存著的網址。
func (e *Engine) TestAlert(ctx context.Context, to, address string, c lang.Code) error {
	saved := e.settings()
	s := config.Settings{AlertURL: address}
	s.Unmask(saved)
	if _, err := config.ParseAlertURL(s.AlertURL); err != nil {
		return config.Problems{config.NewProblem("", "settings.alertUrl", lang.Wrap(err))}
	}
	if err := e.alertSender().Send(ctx, to, s.AlertURL, alerts.Test(time.Now(), c)); err != nil {
		return err
	}
	return nil
}

// RunAlerts 有要通知的事就送出去，直到 ctx 結束。report 收到讀不到事件的原因，同樣的只說一次。
func (e *Engine) RunAlerts(ctx context.Context, report func(error)) {
	a := alerting{e: e}
	told := ""
	for {
		if err := a.look(ctx, time.Now()); err != nil && ctx.Err() == nil && err.Error() != told {
			told = err.Error()
			report(err)
		}
		if !rest(ctx, alertLook) {
			return
		}
	}
}

// rest 等一段時間，中間 ctx 結束就回傳 false。
func rest(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// alerting 是看到哪裡了。
type alerting struct {
	e      *Engine
	on     bool
	since  time.Time // 從什麼時候開始，之前的不送
	at     EventCursor
	gather alerts.Gather
}

func (a *alerting) look(ctx context.Context, now time.Time) error {
	s := a.e.settings()
	if s.AlertTo == "" {
		a.on = false
		return nil
	}
	if !a.on {
		_, at, err := a.e.EventsAfter(ctx, EventCursor{}, 1, a.e.Speaks())
		if err != nil {
			return err
		}
		a.on, a.since, a.at, a.gather = true, now, at, alerts.Gather{}
	}
	list, at, err := a.e.EventsAfter(ctx, a.at, alertMost, a.e.Speaks())
	if err != nil {
		return err
	}
	a.at = at
	for _, ev := range list {
		// 背景程式剛剛才連上的話，會拿到以前的
		if slices.Contains(s.AlertOn, alerts.KindOf(ev)) && !ev.At.Before(a.since) {
			a.gather.Add(ev)
		}
	}
	every, _ := config.ParseDuration(s.AlertGroup) // 存進來時檢查過了
	if items := a.gather.Due(now, every); len(items) > 0 {
		a.e.sendAlert(ctx, alerts.New(items, now, a.e.Speaks()))
	}
	return nil
}

// sendAlert 送一則，送不出去就隔一段時間再試。最後還是失敗就記成事件。
func (e *Engine) sendAlert(ctx context.Context, m alerts.Message) {
	wait := alertWait
	for try := 1; ; try++ {
		s := e.settings() // 等的時候使用者可能改了網址，或不要通知了
		if s.AlertTo == "" {
			return
		}
		err := e.alertSender().Send(ctx, s.AlertTo, s.AlertURL, m)
		if err == nil || ctx.Err() != nil {
			return
		}
		if !err.Again || try >= s.AlertTries {
			e.Note(ctx, events.Event{Kind: events.Alert, Bad: true, Say: lang.T("無法傳送通知：{why}", err.Text)})
			return
		}
		if !rest(ctx, min(alertRest, max(wait, err.After))) {
			return
		}
		wait *= 4
	}
}

// WatchTargets 定時看好幾個目標的網域，壞掉和恢復都記成事件，直到 ctx 結束。
func (e *Engine) WatchTargets(ctx context.Context) {
	w := targetWatch{}
	for rest(ctx, targetLook) {
		c, err := e.Store.Load()
		if err != nil { // 設定檔壞掉，畫面會說
			continue
		}
		now, err := e.Targets(ctx, c)
		if err != nil { // Caddy 正在重新啟動，等一下再看
			continue
		}
		c.Sites = slices.DeleteFunc(c.Sites, func(s config.Site) bool { return now[s.ID] == nil })
		reach := map[string]string{}
		if len(c.Sites) > 0 {
			reach = e.Reach(ctx, c)
		}
		if ctx.Err() != nil {
			return
		}
		for _, x := range w.look(now, reach) {
			name := c.Sites[c.SiteIndex(x.site)].Title()
			ev := events.Event{Kind: events.Down, Bad: true, Site: x.site, Say: lang.T("{domain}的目標{target}無法連線", name, x.target)}
			if x.up {
				ev = events.Event{Kind: events.Up, Site: x.site, Say: lang.T("{domain}的目標{target}已恢復", name, x.target)}
			}
			e.Note(ctx, ev)
		}
	}
}

type targetAt struct{ site, target string }

type health int

const (
	fine  health = iota + 1
	shaky        // 看到一次不好，再一次才算壞掉
	down
)

// targetWatch 記得每個目標上次怎樣。還沒看過好的樣子的不在裡面：電腦剛開機、伺服器還沒開，不算壞掉。
type targetWatch map[targetAt]health

type targetTurn struct {
	targetAt
	up bool
}

// look 比對這次看到的，回傳剛壞掉和剛恢復的。Caddy 不送請求過去的，和連不到的，都算不好：
// 沒有設定時檢查的網域，壞掉過一陣子 Caddy 就會忘記，只看 Caddy 會以為已經好了。
func (w *targetWatch) look(now map[string]map[string]caddy.Target, reach map[string]string) (turns []targetTurn) {
	next := targetWatch{} // 已經拿掉的目標就忘記
	for site, targets := range now {
		for target, t := range targets {
			at, state := targetAt{site, target}, reach[target]
			before, known := (*w)[at]
			switch bad := t.Skipped || (state != "" && state != hostaddr.Reachable); {
			case !bad:
				next[at] = fine
				if before == down {
					turns = append(turns, targetTurn{at, true})
				}
			case !known:
			case before == fine:
				next[at] = shaky
			default:
				next[at] = down
				if before == shaky {
					turns = append(turns, targetTurn{at, false})
				}
			}
		}
	}
	*w = next
	slices.SortFunc(turns, func(a, b targetTurn) int { return cmp.Or(cmp.Compare(a.site, b.site), cmp.Compare(a.target, b.target)) })
	return turns
}
