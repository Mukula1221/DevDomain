package host

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"devdomain/internal/host/control"
	"devdomain/internal/host/gate"
	"devdomain/internal/host/registry"
	"devdomain/internal/testkit/freeport"
)

// alone 是還沒開始跑的 agent，可以直接擺成某個狀態。
func alone(t *testing.T) *agent {
	t.Helper()
	o := control.Options{Dir: t.TempDir(), Version: "0.0.0", Only: t.TempDir(), Port: freeport.Pick(t), HTTPSPort: httpsPort, UIPort: 8900, Listen: []string{"127.0.0.1"}}
	r, err := registry.Open(o.Path("projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	g := gate.New(r, httpsPort)
	t.Cleanup(g.Close)
	a := newAgent(t.Context(), o, r, g)
	t.Cleanup(a.runner.Close)
	return a
}

// docker 卡住時還在等上一次的回答，打不開的網域不能跟著等。
func TestBehindDoesNotWaitForStock(t *testing.T) {
	a := alone(t)
	a.stock.mu.Lock()
	defer a.stock.mu.Unlock()
	done := make(chan struct{})
	go func() {
		a.behind(3000)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(behindWait + 2*time.Second):
		t.Error("等超過說好的時間了")
	}
}

// 恢復的時候使用者可能剛好在切換分支，兩邊不能用同一份。
func TestRecallIsACopy(t *testing.T) {
	a := alone(t)
	s := registry.DefaultSettings()
	s.Reopen = true
	if err := a.registry.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	a.memory.change(func(d *remembers) { d.Use, d.Groups = map[string]string{"p1": "main"}, []string{"g1", "g2"} })
	last := a.recall()
	a.memory.chose("p1", "fix-cart")
	a.setOpen("g1", false)
	if last.Use["p1"] != "main" || !slices.Equal(last.Groups, []string{"g1", "g2"}) {
		t.Errorf("跟著變了：%+v", last)
	}
}

// 正在換 container 時不能移除，停在一半會少掉 container。
func TestDropStackWhileSwapping(t *testing.T) {
	a := alone(t)
	s, err := a.registry.SaveStack(registry.Stack{Name: "infra", Engine: "docker", File: filepath.Join(t.TempDir(), "compose.yaml")})
	if err != nil {
		t.Fatal(err)
	}
	stopped := false
	w := &work{what: pulling, swaps: true, done: make(chan struct{})}
	w.stop = func() { stopped = true; close(w.done) }
	a.works.all[s.ID] = w
	drop := func() int {
		r := httptest.NewRequest("DELETE", control.Path+"stack/"+s.ID, nil)
		r.Header.Set(control.TokenHeader, "secret")
		got := httptest.NewRecorder()
		a.handler("secret", context.CancelFunc(func() {})).ServeHTTP(got, r)
		return got.Code
	}
	if code := drop(); code != http.StatusConflict || stopped {
		t.Fatalf("得到 %d，停掉了 %v", code, stopped)
	}
	close(w.done)
	if code := drop(); code != http.StatusOK {
		t.Errorf("換好之後可以移除，得到 %d", code)
	}
}

// 更新 DevDomain 時伺服器由更新程式開回來，但是哪些群組開著要記得，不然沒有「停止」可以按。
func TestGroupStaysOpenAfterUpdate(t *testing.T) {
	root, main, _ := shop(t)
	o, run := sessions(t, root)
	var id, group string
	run(func(k *kit) {
		id = k.addShop(main)
		var got struct{ ID string }
		if err := k.ask("POST", "group", registry.Group{Name: "all", Members: []registry.Member{{Project: id}}}, &got); err != nil {
			t.Fatal(err)
		}
		group = got.ID
		k.send("POST", "group/"+group+"/start", struct{}{})
		k.until("開好", 15*time.Second, func() bool {
			return k.states() == "main/api=running* main/web=running*" || k.states() == "main/web=running* main/api=running*"
		})
	})
	put(t, o.Path(filepath.Join("update", "job.json")), `{"to":"9.9.9"}`)
	run(func(k *kit) {
		k.send("POST", "start", map[string]any{"project": id, "servers": []string{"web"}}) // 更新程式做的
		k.until("群組還開著", 10*time.Second, func() bool { s := k.state(); return len(s.Groups) == 1 && s.Groups[0].Open })
	})
}
