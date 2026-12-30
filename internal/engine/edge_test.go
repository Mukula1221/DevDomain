package engine

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"devdomain/internal/caddy"
	"devdomain/internal/config"
	"devdomain/internal/edge"
	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
	"devdomain/internal/reply"
)

// opened 是不會真的啟動 Caddy 的 Engine。Caddy 用一支什麼都說好的程式代替。
func opened(t *testing.T) *Engine {
	t.Helper()
	e, err := Open(Options{DataDir: t.TempDir(), RunDir: t.TempDir(), UI: true, HTTPPort: 80, HTTPSPort: 443, UIPort: 8900, HostOverride: "127.0.0.1", Source: caddy.Source{}})
	if err != nil {
		t.Fatal(err)
	}
	bin, _ := e.Caddy.Versions.Active()
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	newRoot(t, e, time.Now().Add(10*365*24*time.Hour))
	return e
}

// fakeHost 假裝是 devdomain-host，記住收到的設定。
type fakeHost struct {
	mu    sync.Mutex
	plans []edge.Plan
	state view.State

	shared   []view.ShareRequest
	unshared []string

	addresses []view.Address
}

func (h *fakeHost) last() edge.Plan {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.plans) == 0 {
		return edge.Plan{}
	}
	return h.plans[len(h.plans)-1]
}

func (h *fakeHost) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.plans)
}

func (h *fakeHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch r.Method + " " + strings.TrimPrefix(r.URL.Path, control.Path) {
	case "GET state":
		reply.JSON(w, 200, h.state)
	case "GET edge/revision":
		revision := ""
		if len(h.plans) > 0 {
			revision = h.plans[len(h.plans)-1].Revision()
		}
		reply.JSON(w, 200, edge.Revision{Revision: revision})
	case "PUT edge":
		var p edge.Plan
		json.NewDecoder(r.Body).Decode(&p)
		h.plans = append(h.plans, p)
		reply.JSON(w, 200, edge.State{})
	case "POST share":
		var x view.ShareRequest
		json.NewDecoder(r.Body).Decode(&x)
		h.shared = append(h.shared, x)
		reply.JSON(w, 200, view.Link{})
	case "GET share":
		reply.JSON(w, 200, view.Sharing{Addresses: h.addresses})
	case "DELETE share":
		h.unshared = append(h.unshared, r.URL.Query().Get("of"))
		reply.JSON(w, 200, h.state)
	default:
		http.NotFound(w, r)
	}
}

func hosted(t *testing.T) (*Engine, *fakeHost, *httptest.Server) {
	t.Helper()
	e, h := opened(t), &fakeHost{}
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	e.HostToken, e.HostPort = "secret", portOf(t, s.URL)
	return e, h, s
}

func to(port int, target string) config.Forward {
	f := config.NewForward()
	f.Port, f.Targets = port, []string{target}
	return f
}

func problemsIn(t *testing.T, err error) config.Problems {
	t.Helper()
	var ps config.Problems
	if !errors.As(err, &ps) {
		t.Fatalf("要指出是哪個欄位，得到 %v", err)
	}
	return ps
}

// 存好設定就馬上送過去，不用等下一次比對。
func TestForwardIsSentRightAway(t *testing.T) {
	e, h, _ := hosted(t)
	ctx := t.Context()
	f, err := e.SaveForward(ctx, to(5433, "DB.internal:5432"))
	if err != nil {
		t.Fatal(err)
	}
	if got := h.last(); f.ID == "" || f.Rev != 1 || len(got.Forwards) != 1 || got.Forwards[0].Targets[0] != "db.internal:5432" || got.Recent != 50 || len(got.Certs) != 0 {
		t.Errorf("得到 %+v %+v", f, got)
	}
	old := f
	f.Name = "測試資料庫"
	if f, err = e.SaveForward(ctx, f); err != nil || f.Rev != 2 || h.last().Forwards[0].Name != "測試資料庫" {
		t.Errorf("得到 %+v %v", f, err)
	}
	if _, err := e.SaveForward(ctx, old); !errors.Is(err, ErrForwardStale) {
		t.Errorf("別的地方改過了要說，得到 %v", err)
	}
	if err := e.PauseForward(ctx, f.ID, true); err != nil || !h.last().Forwards[0].Paused {
		t.Errorf("得到 %v", err)
	}
	if err := e.PauseForward(ctx, f.ID, false); err != nil || h.last().Forwards[0].Paused {
		t.Errorf("得到 %v", err)
	}
	if err := e.DeleteForward(ctx, f.ID); err != nil || len(h.last().Forwards) != 0 {
		t.Errorf("刪掉也要馬上送，得到 %v", err)
	}
	for _, err := range []error{e.DeleteForward(ctx, f.ID), e.PauseForward(ctx, f.ID, true)} {
		if !errors.Is(err, ErrNoForward) {
			t.Errorf("得到 %v", err)
		}
	}
	history, err := e.Store.History()
	if err != nil || history[0].Label != "刪除 port 轉送「測試資料庫」" || history[4].Label != "新增 port 轉送「localhost:5433」" {
		t.Errorf("變更紀錄要看得出做了什麼：%+v %v", history, err)
	}
	sent := h.count()
	if err := e.SaveSettings(ctx, config.DefaultSettings()); err != nil || h.count() != sent {
		t.Errorf("沒有轉送時不用一直送，送了 %d 次，%v", h.count()-sent, err)
	}
}

// 網域指到哪些伺服器要馬上讓背景程式知道，資料夾不見時才不會把它們從清單拿掉。
func TestLinkedServersAreSent(t *testing.T) {
	e, h, _ := hosted(t)
	ctx := t.Context()
	if err := e.SyncEdge(ctx); err != nil || h.last().Linked == nil {
		t.Fatalf("沒有網域時也要說沒有，不然背景程式會以為還不知道：%+v %v", h.last(), err)
	}
	s := config.NewSite()
	s.Domains, s.Type, s.Project, s.Server = []string{"shop"}, config.TypeProject, "p1", "web"
	s.Rules = []config.Rule{{Path: "/api", Action: s.Action}, {Path: "/v1", Action: s.Action}}
	s.Rules[0].Server = "api"
	saved, err := e.SaveSite(ctx, SiteInput{Site: s})
	if err != nil {
		t.Fatal(err)
	}
	want := []edge.Linked{{Project: "p1", Server: "web"}, {Project: "p1", Server: "api"}}
	if got := h.last().Linked; !slices.Equal(got, want) {
		t.Errorf("得到 %v", got)
	}
	if err := e.PauseSite(ctx, saved.ID, true); err != nil || !slices.Equal(h.last().Linked, want) {
		t.Errorf("暫停的之後還會打開，也要算：%v %v", h.last().Linked, err)
	}
	if saved, err = e.Site(saved.ID); err != nil {
		t.Fatal(err)
	}
	saved.Rules, saved.Type, saved.Body = nil, config.TypeRespond, "ok"
	if _, err = e.SaveSite(ctx, SiteInput{Site: saved}); err != nil || h.last().Linked == nil || len(h.last().Linked) != 0 {
		t.Errorf("改成別的類型就不算了，原本選的專案還留在設定裡：%v %v", h.last().Linked, err)
	}
}

func TestForwardCertsAreSent(t *testing.T) {
	e, h, _ := hosted(t)
	f := to(6380, "localhost:6379")
	f.Options.TLS, f.Options.CertDomain = config.TLSOn, "cache"
	if _, err := e.SaveForward(t.Context(), f); err != nil {
		t.Fatal(err)
	}
	cert := h.last().Certs["cache.localhost"]
	if !strings.Contains(cert.Cert, "BEGIN CERTIFICATE") || !strings.Contains(cert.Key, "PRIVATE KEY") {
		t.Errorf("得到 %+v", h.last().Certs)
	}
}

// devdomain-host 沒開的時候照樣存得起來，開了之後會自己補上。
func TestSyncCatchesUp(t *testing.T) {
	e, h, s := hosted(t)
	real := e.HostPort
	e.HostPort = 1 // 沒有人在聽
	if _, err := e.SaveForward(t.Context(), to(5433, "localhost:5432")); err != nil {
		t.Fatalf("背景程式沒開不能擋住存設定：%v", err)
	}
	if err := e.SyncEdge(t.Context()); !errors.Is(err, control.ErrDown) {
		t.Errorf("得到 %v", err)
	}
	e.HostPort = real
	if err := e.SyncEdge(t.Context()); err != nil || h.count() != 1 {
		t.Fatalf("送了 %d 次，%v", h.count(), err)
	}
	if err := e.SyncEdge(t.Context()); err != nil || h.count() != 1 {
		t.Errorf("一樣的就不用再送，送了 %d 次，%v", h.count(), err)
	}
	h.mu.Lock()
	h.plans = nil // 重裝過，什麼都不記得
	h.mu.Unlock()
	if err := e.SyncEdge(t.Context()); err != nil || len(h.last().Forwards) != 1 {
		t.Errorf("要再送一次：%v", err)
	}
	_ = s
}

func TestForwardConflictsWithProjects(t *testing.T) {
	e, h, _ := hosted(t)
	h.state = view.State{State: registry.State{Projects: []registry.ProjectState{{Project: registry.Project{ID: "p1", Name: "shop", Servers: []registry.Server{{Path: "web", Port: 3000}}}}}}}
	_, err := e.SaveForward(t.Context(), to(3000, "localhost:5432"))
	if ps := problemsIn(t, err); ps[0].Field != "port" || !strings.Contains(ps[0].Message, "shop") {
		t.Errorf("得到 %v", ps)
	}
	udp := to(3000, "localhost:5432")
	udp.Protocol = config.UDP
	if _, err := e.SaveForward(t.Context(), udp); err != nil {
		t.Errorf("UDP 不會跟網站搶：%v", err)
	}
	own := to(e.HostPort, "localhost:5432")
	_, err = e.SaveForward(t.Context(), own)
	if ps := problemsIn(t, err); ps[0].Field != "port" {
		t.Errorf("devdomain-host 自己的 port 不能用：%v", ps)
	}

	f, err := e.SaveForward(t.Context(), to(3001, "localhost:5432"))
	if err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	h.state.Projects[0].Servers[0].Port = 3001 // 專案後來才用到這個 port
	h.mu.Unlock()
	f.Name = "改名稱"
	if f, err = e.SaveForward(t.Context(), f); err != nil {
		t.Errorf("沒有動 port 就不能擋：%v", err)
	}
	if err := e.PauseForward(t.Context(), f.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := e.PauseForward(t.Context(), f.ID, false); err == nil {
		t.Error("恢復之前要再檢查一次")
	}
}

func TestWhereForwardsCannotRun(t *testing.T) {
	e := opened(t)
	f := to(5433, "localhost:5432")
	f.Options.SSH = "me@bastion"
	_, err := e.SaveForward(t.Context(), f)
	if ps := problemsIn(t, err); ps[0].Field != "options.ssh" {
		t.Errorf("container 裡沒有使用者的 SSH 金鑰：%v", ps)
	}
	e.UI = false // 直接用 docker compose 開的 cmd 版
	if e.Edge(config.DefaultSettings()) != nil {
		t.Error("沒有程式可以跑")
	}
	_, err = e.SaveForward(t.Context(), to(5433, "localhost:5432"))
	if ps := problemsIn(t, err); ps[0].Field != "port" {
		t.Errorf("得到 %v", ps)
	}
}

// 沒有 devdomain-host 時，管理程式自己跑，指令從 socket 跟它說話。
func TestEdgeInsideContainer(t *testing.T) {
	e := opened(t)
	l, err := net.Listen("unix", e.EdgeSocket())
	if err != nil {
		t.Fatal(err)
	}
	h := &fakeHost{}
	s := &http.Server{Handler: h}
	go s.Serve(l)
	t.Cleanup(func() { s.Close() })
	if _, err := e.SaveForward(t.Context(), to(5433, "localhost:5432")); err != nil || len(h.last().Forwards) != 1 {
		t.Errorf("得到 %+v %v", h.last(), err)
	}
	if filepath.Dir(e.EdgeSocket()) != e.RunDir {
		t.Error("要放在執行時才有的資料夾")
	}
}

// 同一個 port 可以存好幾筆，只是不能同時開。名稱不一樣的都是還沒有的。
func TestMergeForwardsOnTheSamePort(t *testing.T) {
	e, _, _ := hosted(t)
	ctx := t.Context()
	if _, err := e.SaveForward(ctx, to(5433, "db.internal:5432")); err != nil {
		t.Fatal(err)
	}
	c := config.Default()
	production, testing, unnamed := to(5433, "prod.internal:5432"), to(5433, "test.internal:5432"), to(5433, "elsewhere.test:5432")
	production.Name, testing.Name, testing.Paused = "正式", "模擬", true
	c.Forwards = []config.Forward{production, testing, unnamed}
	got, err := e.Merge(ctx, c.Clone())
	if err != nil || got.Forwards != 2 || !slices.Equal(got.Skipped, []string{"localhost:5433"}) || !slices.Equal(got.Held, []string{"正式"}) {
		t.Errorf("得到 %+v %v", got, err)
	}
	if got, err := e.Merge(ctx, c.Clone()); !errors.Is(err, errNothingNew) {
		t.Errorf("再匯入一次不能變成兩份，得到 %+v %v", got, err)
	}
}

// 還沒看過的，不能靠再匯入一次就打開。
func TestImportTwiceStaysPaused(t *testing.T) {
	e, _, _ := hosted(t)
	ctx := t.Context()
	c := config.Default()
	c.Forwards = []config.Forward{to(5433, "elsewhere.test:5432")}
	for range 2 {
		got, err := e.Import(ctx, c.Clone())
		if err != nil || len(got.Held) != 1 {
			t.Errorf("得到 %+v %v", got, err)
		}
	}
	if now, _ := e.Store.Load(); !now.Forwards[0].Paused {
		t.Error("還沒看過就打開了")
	}
}

// 匯入的檔案可能是別人給的，轉送要先看過才能開。
func TestImportForwards(t *testing.T) {
	e, h, _ := hosted(t)
	ctx := t.Context()
	mine, err := e.SaveForward(ctx, to(5433, "db.internal:5432"))
	if err != nil {
		t.Fatal(err)
	}
	file := func(list ...config.Forward) config.Config {
		c := config.Default()
		c.Forwards = list
		return c
	}
	fresh := to(5434, "elsewhere.test:5432")
	fresh.Name = "別人的"
	got, err := e.Merge(ctx, file(mine, fresh))
	if err != nil || got.Forwards != 1 || !slices.Equal(got.Skipped, []string{"localhost:5433"}) || !slices.Equal(got.Held, []string{"別人的"}) {
		t.Errorf("得到 %+v %v", got, err)
	}
	if p := h.last(); len(p.Forwards) != 2 || p.Forwards[0].Paused || !p.Forwards[1].Paused {
		t.Errorf("得到 %+v", p.Forwards)
	}
	if _, err := e.Merge(ctx, file(mine)); !errors.Is(err, errNothingNew) {
		t.Errorf("得到 %v", err)
	}
	got, err = e.Import(ctx, file(mine))
	if err != nil || got.Forwards != 1 || len(got.Held) != 0 {
		t.Errorf("得到 %+v %v", got, err)
	}
	c, _ := e.Store.Load()
	if len(c.Forwards) != 1 || c.Forwards[0].Paused || c.Forwards[0].Rev <= mine.Rev {
		t.Errorf("跟現在一樣的照舊，版本要變大：%+v", c.Forwards)
	}
}

func TestMailIsSent(t *testing.T) {
	e, h, _ := hosted(t)
	ctx := t.Context()
	if err := e.SetMail(ctx, true); err != nil {
		t.Fatal(err)
	}
	if m := h.last().Mail; m != (edge.Mail{On: true, Port: 1025, Keep: 200, MaxSize: "25MB"}) || len(h.last().Certs) != 0 {
		t.Errorf("得到 %+v", m)
	}
	c, _ := e.Store.Load()
	s := c.Settings
	s.MailTLS, s.MailNotify = true, true
	if err := e.SaveSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	if got := h.last(); !got.Mail.TLS || !got.Mail.Notify || got.Certs[""].Cert == "" {
		t.Errorf("要加密就要有憑證：%+v", got.Mail)
	}
	if err := e.SetMail(ctx, false); err != nil || h.last().Mail.On {
		t.Errorf("得到 %+v %v", h.last().Mail, err)
	}
	history, err := e.Store.History()
	if err != nil || history[0].Label != "停止收信" || history[2].Label != "開始收信" {
		t.Errorf("得到 %+v %v", history, err)
	}
}

func TestMailPortConflicts(t *testing.T) {
	e, h, _ := hosted(t)
	h.state = view.State{State: registry.State{Projects: []registry.ProjectState{{Project: registry.Project{ID: "p1", Name: "shop", Servers: []registry.Server{{Path: "web", Port: 1025}}}}}}}
	ps := problemsIn(t, e.SetMail(t.Context(), true))
	if ps[0].Site != "" || ps[0].Field != "settings.mailPort" || !strings.Contains(ps[0].Message, "shop") {
		t.Errorf("得到 %+v", ps)
	}
	s := config.DefaultSettings()
	s.MailOn, s.MailPort = true, e.HostPort
	if ps := problemsIn(t, e.SaveSettings(t.Context(), s)); ps[0].Field != "settings.mailPort" {
		t.Errorf("devdomain-host 自己的 port 不能用：%v", ps)
	}
	s.MailPort = 1025
	if ps := problemsIn(t, e.SaveSettings(t.Context(), s)); ps[0].Field != "settings.mailPort" {
		t.Errorf("從設定打開也要檢查：%v", ps)
	}
	e = opened(t)
	e.UI = false
	if err := e.SetMail(t.Context(), true); err == nil {
		t.Error("沒有程式可以收信時要說")
	}
}

// 收信的開關在「信件」頁，「設定」頁的重設不能順便關掉。
func TestResetSettingsKeepsMail(t *testing.T) {
	e := opened(t)
	s := config.DefaultSettings()
	s.MailOn, s.MailPort, s.LogKeep = true, 2525, 9
	if err := e.SaveSettings(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	if err := e.ResetSettings(t.Context()); err != nil {
		t.Fatal(err)
	}
	c, _ := e.Store.Load()
	if !c.Settings.MailOn || c.Settings.MailPort != 2525 || c.Settings.LogKeep != 3 {
		t.Errorf("得到 %+v", c.Settings)
	}
}
