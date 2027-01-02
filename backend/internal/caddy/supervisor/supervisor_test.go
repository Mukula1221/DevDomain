package supervisor_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/caddy"
	"devdomain/internal/caddy/supervisor"
	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/events"
	"devdomain/internal/testkit"
	"devdomain/lang"
)

func start(t *testing.T) (*engine.Engine, *supervisor.Supervisor, func()) {
	t.Helper()
	e := testkit.Open(t, nil)
	s, stop := testkit.Start(t, e)
	return e, s, stop
}

func newSite(domain string) engine.SiteInput {
	s := config.NewSite()
	s.Domains, s.Type, s.Body = []string{domain}, config.TypeRespond, "ok"
	s.Options.HTTPS = config.HTTPSBoth
	return engine.SiteInput{Site: s}
}

func body(e *engine.Engine, domain string) string {
	req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/", e.HTTPPort), nil)
	req.Host = domain
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err.Error()
	}
	defer res.Body.Close()
	var b bytes.Buffer
	b.ReadFrom(res.Body)
	return b.String()
}

// already 是到目前為止記到哪裡。好幾個測試同時在複製執行檔時，第一次啟動偶爾要重試，不能算進去。
func already(t *testing.T, e *engine.Engine) engine.EventCursor {
	t.Helper()
	for began := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		// 「已啟動」比狀態變成執行中晚一點才記
		list, at, err := e.EventsAfter(t.Context(), engine.EventCursor{}, 1, lang.Source)
		if err != nil || time.Since(began) > 5*time.Second {
			t.Fatal("等不到 Caddy 已啟動的事件", err)
		}
		if len(list) > 0 && !list[0].Bad {
			return at
		}
	}
}

// wantHappened 檢查 since 之後記下來的事，一件一行，只看開頭。版本換成 vX，每次測試的不一樣。
func wantHappened(t *testing.T, e *engine.Engine, since engine.EventCursor, want ...string) {
	t.Helper()
	list, _, err := e.EventsAfter(t.Context(), since, 100, lang.Source)
	if err != nil {
		t.Fatal(err)
	}
	_, version := e.Caddy.Versions.Active()
	var got []string
	for _, x := range list {
		got = append(got, x.Kind+" "+strings.ReplaceAll(x.Text, version, "vX"))
	}
	same := len(got) == len(want)
	for i, begins := range want {
		same = same && strings.HasPrefix(got[i], begins)
	}
	if !same {
		t.Errorf("記下來的是\n%s\n要的是\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestRestartsAndStops(t *testing.T) {
	t.Parallel()
	e, s, stop := start(t)
	since := already(t, e)
	if _, err := e.SaveSite(t.Context(), newSite("shop")); err != nil {
		t.Fatal(err)
	}
	if got := body(e, "shop.localhost"); got != "ok" {
		t.Fatalf("得到 %q", got)
	}
	before := s.Starts()
	if err := e.Restart(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := s.WaitStarted(ctx, before); err != nil || s.Starts() != before+1 {
		t.Fatalf("得到 %v，啟動 %d 次", err, s.Starts())
	}
	if got := body(e, "shop.localhost"); got != "ok" {
		t.Errorf("重新啟動後設定不見了：%q", got)
	}
	stop()
	if e.Caddy.Running(t.Context()) {
		t.Error("停止之後 Caddy 不應該還在跑")
	}
	wantHappened(t, e, since, "add 新增 shop.localhost", "caddy 重新啟動 Caddy", "caddy Caddy vX 已啟動")
}

func TestCrashIsRecorded(t *testing.T) {
	t.Parallel()
	e, s, _ := start(t)
	since, before := already(t, e), s.Starts()
	if err := exec.Command("pkill", "-9", "-f", filepath.Join(e.DataDir, "devdomain", "Caddyfile")).Run(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := s.WaitStarted(ctx, before); err != nil {
		t.Fatal(err)
	}
	wantHappened(t, e, since, "crash Caddy 異常停止：", "caddy Caddy vX 已啟動")
}

// 一直起不來時會一直重試，同樣的原因只記一次。
func TestSameFailureIsRecordedOnce(t *testing.T) {
	t.Parallel()
	e := testkit.Open(t, nil)
	if err := e.Caddy.Versions.EnsureFirst(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	taken, err := net.Listen("tcp", ":"+strconv.Itoa(e.HTTPSPort))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	log := &bytes.Buffer{}
	s := supervisor.New(e.Caddy, e.PrepareCaddyfile, log)
	s.Note = e.Note
	go func() { s.Run(ctx); close(done) }()
	time.Sleep(4 * time.Second) // 隔 1 秒、2 秒重試
	cancel()
	<-done
	taken.Close()
	if n := strings.Count(log.String(), "using config from file"); n < 2 { // Caddy 每次啟動都會印
		t.Fatalf("應該重試過，只有 %d 次：%s", n, log)
	}
	list, _, err := e.EventsAfter(t.Context(), engine.EventCursor{}, 100, lang.Source)
	if err != nil || len(list) == 0 {
		t.Fatalf("沒有記到：%v", err)
	}
	seen := map[string]bool{}
	for _, x := range list {
		if x.Kind != events.Failed || !x.Bad || seen[x.Text] {
			t.Errorf("記了兩次，或不是失敗：%+v", x)
		}
		seen[x.Text] = true
	}
}

func TestBadVersionIsReplacedByTheOldOne(t *testing.T) {
	t.Parallel()
	e, s, _ := start(t)
	since := already(t, e)
	_, good := e.Caddy.Versions.Active()
	dir := filepath.Join(e.DataDir, "devdomain", "bin", "v9.9.9")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	fake := "#!/bin/sh\necho 'Error: 這一版壞了' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "caddy"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(e.Caddy.Versions.Switch("v9.9.9"), e.Restart(t.Context())); err != nil {
		t.Fatal(err)
	}
	testkit.WaitRunning(t, s)
	if _, v := e.Caddy.Versions.Active(); v != good {
		t.Errorf("得到 %s，要換回 %s", v, good)
	}
	if n := s.Status().Notice; !strings.Contains(n, "v9.9.9 無法啟動") || !strings.Contains(n, "這一版壞了") {
		t.Errorf("說明不清楚：%q", n)
	}
	wantHappened(t, e, since, "caddy 重新啟動 Caddy", "fail Caddy v9.9.9 無法啟動，已還原到 vX", "caddy Caddy vX 已啟動")
}

func TestEngineKeepsOldConfigWhenCaddyRefuses(t *testing.T) {
	t.Parallel()
	e, _, _ := start(t)
	good, err := e.SaveSite(t.Context(), newSite("shop"))
	if err != nil {
		t.Fatal(err)
	}
	bad := good
	bad.Body, bad.Options.Custom = "changed", "header X-A 1\nno_such_thing"
	_, err = e.SaveSite(t.Context(), engine.SiteInput{Site: bad})
	var ps config.Problems
	if !errors.As(err, &ps) || ps[0].Site != good.ID || ps[0].Field != "options.custom" || !strings.Contains(ps[0].Message, "第 2 行") {
		t.Errorf("得到 %v", err)
	}
	if got := body(e, "shop.localhost"); got != "ok" {
		t.Errorf("原本的網域不能受影響：%q", got)
	}
	if now, _ := e.Site(good.ID); now.Body != "ok" || now.Rev != good.Rev {
		t.Errorf("被拒絕的設定不能存：%+v", now)
	}
}

func TestEngineNoticesConcurrentEdits(t *testing.T) {
	t.Parallel()
	e, _, _ := start(t)
	mine, err := e.SaveSite(t.Context(), newSite("shop"))
	if err != nil {
		t.Fatal(err)
	}
	theirs := mine
	theirs.Body = "from cli"
	if _, err := e.SaveSite(t.Context(), engine.SiteInput{Site: theirs}); err != nil {
		t.Fatal(err)
	}
	mine.Body = "from browser"
	if _, err := e.SaveSite(t.Context(), engine.SiteInput{Site: mine}); !errors.Is(err, engine.ErrStale) {
		t.Errorf("得到 %v", err)
	}
	if err := e.DeleteSite(t.Context(), mine.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SaveSite(t.Context(), engine.SiteInput{Site: mine}); !errors.Is(err, engine.ErrGone) {
		t.Errorf("得到 %v", err)
	}
}

func TestEngineDailyOperations(t *testing.T) {
	t.Parallel()
	e, _, _ := start(t)
	ctx := t.Context()
	a, err := e.SaveSite(ctx, newSite("a"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.SaveSite(ctx, newSite("b")); err != nil {
		t.Fatal(err)
	}
	want := func(step, domain, text string) {
		t.Helper()
		if got := body(e, domain+".localhost"); !strings.Contains(got, text) {
			t.Errorf("%s：%s 得到 %q", step, domain, got)
		}
	}
	do := func(step string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s：%v", step, err)
		}
	}
	do("單筆暫停", e.PauseSite(ctx, "a", true))
	want("單筆暫停", "a", "已暫停")
	want("單筆暫停", "b", "ok")
	do("單筆啟動", e.PauseSite(ctx, "a.localhost", false))
	want("單筆啟動", "a", "ok")
	do("全部暫停", e.PauseAll(ctx, true))
	want("全部暫停", "b", "已暫停")
	do("全部啟動", e.PauseAll(ctx, false))

	do("刪除", e.DeleteSite(ctx, a.ID))
	first := 0
	a.ID, a.Rev = "", 0
	if _, err := e.SaveSite(ctx, engine.SiteInput{Site: a, Position: &first}); err != nil {
		t.Fatal(err)
	}
	c, _ := e.Store.Load()
	if len(c.Sites) != 2 || c.Sites[0].Domains[0] != "a.localhost" {
		t.Errorf("復原要放回原本的位置：%+v", c.Sites)
	}

	c.Settings.LogKeep = 9
	do("修改設定", e.SaveSettings(ctx, c.Settings))
	do("重設設定", e.ResetSettings(ctx))
	if c, _ := e.Store.Load(); c.Settings.LogKeep != 3 || len(c.Sites) != 2 {
		t.Errorf("重設設定要留著網域：%+v", c)
	}
	do("全部重設", e.ResetAll(ctx))
	if c, _ := e.Store.Load(); len(c.Sites) != 0 {
		t.Errorf("得到 %+v", c.Sites)
	}
	if _, err := e.CertInfo(); err != nil {
		t.Errorf("全部重設要留著憑證：%v", err)
	}
	h, _ := e.Store.History()
	do("還原", e.Restore(ctx, h[1].ID))
	want("還原", "a", "ok")
	h, _ = e.Store.History()
	do("還原已經還原過的", e.Restore(ctx, h[0].ID))
	if h, _ := e.Store.History(); !strings.HasPrefix(h[0].Label, "還原到 ") || strings.Count(h[0].Label, "還原到") != 1 || !strings.HasSuffix(h[0].Label, "（重設設定）") {
		t.Errorf("得到 %+v", h[0])
	}
}

func TestEngineRestoresABrokenFile(t *testing.T) {
	t.Parallel()
	e, s, _ := start(t)
	if _, err := e.SaveSite(t.Context(), newSite("shop")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.DataDir, "devdomain", "config.json"), []byte("{壞掉"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.PauseAll(t.Context(), true); !errors.Is(err, config.ErrBroken) {
		t.Errorf("得到 %v", err)
	}
	before := s.Starts()
	if err := e.Restart(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := s.WaitStarted(ctx, before); err != nil {
		t.Fatalf("設定檔壞掉時 Caddy 還是要起得來：%v", err)
	}
	if got := body(e, "shop.localhost"); got != "ok" {
		t.Errorf("要沿用上次的設定，得到 %q", got)
	}
	h, err := e.Store.History()
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Restore(t.Context(), h[0].ID); err != nil {
		t.Fatal(err)
	}
	if c, err := e.Store.Load(); err != nil || len(c.Sites) != 1 {
		t.Errorf("得到 %+v, %v", c, err)
	}
}

func TestPasswordIsHashed(t *testing.T) {
	t.Parallel()
	e, _, _ := start(t)
	in := newSite("shop")
	in.Options.Username, in.Password = "dev", "secret"
	s, err := e.SaveSite(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(e.DataDir, "devdomain", "config.json"))
	if !strings.HasPrefix(s.Options.PasswordHash, "$2") || bytes.Contains(b, []byte("secret")) {
		t.Error("密碼不能存原文")
	}
}

func TestChangesWhileCaddyIsDown(t *testing.T) {
	t.Parallel()
	e, _, stop := start(t)
	stop()
	if _, err := e.SaveSite(t.Context(), newSite("shop")); err != nil {
		t.Errorf("Caddy 沒在跑也要能存：%v", err)
	}
	bad := newSite("bad")
	bad.Options.Custom = "nope"
	if _, err := e.SaveSite(t.Context(), bad); err == nil || errors.Is(err, caddy.ErrDown) {
		t.Errorf("還是要檢查設定：%v", err)
	}
}

// 記錄檔多大、留幾份，Caddy 換設定時不會重新看，要重新打開才有用。
func TestLogLimitsNeedARestart(t *testing.T) {
	t.Parallel()
	e, s, stop := start(t)
	defer stop()
	already(t, e)
	if _, err := e.SaveSite(t.Context(), newSite("shop")); err != nil {
		t.Fatal(err)
	}
	c, _ := e.Store.Load()
	before := s.Starts()
	c.Settings.StatsDays = 9
	if err := e.SaveSettings(t.Context(), c.Settings); err != nil || s.Starts() != before || !e.Caddy.Running(t.Context()) {
		t.Fatalf("改別的設定不用重新啟動：%v，啟動 %d 次", err, s.Starts())
	}
	c.Settings.LogKeep = 0
	if err := e.SaveSettings(t.Context(), c.Settings); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := s.WaitStarted(ctx, before); err != nil || s.Starts() != before+1 {
		t.Fatalf("得到 %v，啟動 %d 次", err, s.Starts())
	}
	if got := body(e, "shop.localhost"); got != "ok" {
		t.Errorf("重新啟動之後得到 %q", got)
	}
}
