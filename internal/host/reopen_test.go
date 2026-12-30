package host

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/scan"
	"devdomain/internal/testkit/freeport"
	"devdomain/lang"
)

// sessions 每次呼叫 run 就是打開一次 DevDomain，做完事情再關掉。設定和清單留在同一個資料夾。
func sessions(t *testing.T, root string, change ...func(*control.Options)) (o control.Options, run func(work func(k *kit))) {
	t.Helper()
	o = control.Options{Dir: t.TempDir(), Version: "0.0.0", Only: root, Port: freeport.Pick(t), HTTPSPort: httpsPort, UIPort: 8900, Listen: []string{"127.0.0.1"}}
	for _, f := range change {
		f(&o)
	}
	put(t, o.Path("projects.json"), `{"schema":1,"settings":{"askAfter":"0s","checkEvery":"200ms","reopen":true},"groups":[],"projects":[]}`)
	return o, func(work func(k *kit)) {
		t.Helper()
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- Serve(ctx, o) }()
		k := &kit{t, o}
		k.until("啟動", 5*time.Second, func() bool { _, err := control.Local(o).State(t.Context()); return err == nil })
		work(k)
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

// addShop 把 shop 的兩個伺服器加進清單。
func (k *kit) addShop(main string) (id string) {
	k.t.Helper()
	for _, name := range []string{"web", "api"} {
		k.send("POST", "project", map[string]any{"folder": filepath.Join(main, name), "command": self(name), "port": usualPort(k.t)})
	}
	return k.shop().ID
}

// quiet 等一下，確定沒有東西會自己開起來。
func (k *kit) quiet(what string) {
	k.t.Helper()
	time.Sleep(2 * time.Second)
	if got := k.states(); got != "" {
		k.t.Errorf("%s，得到 %s", what, got)
	}
}

func TestReopen(t *testing.T) {
	root, main, branch := shop(t)
	put(t, filepath.Join(branch, "api", "Shop.Api.csproj"), "")
	_, run := sessions(t, root)
	var id string
	run(func(k *kit) {
		id = k.addShop(main)
		k.send("POST", "start", map[string]any{"project": id, "copy": "main", "servers": []string{"api"}})
		k.send("POST", "start", map[string]any{"project": id, "copy": "fix-cart", "servers": []string{"web"}, "use": true})
		k.until("開好", 10*time.Second, func() bool { return k.states() == "main/api=running* fix-cart/web=running*" })
	})
	run(func(k *kit) {
		k.until("恢復", 15*time.Second, func() bool { return k.states() == "main/api=running* fix-cart/web=running*" })
		if p := k.shop(); p.Now != "fix-cart" || !p.Picked {
			t.Errorf("網址要接回原本的分支，得到 %s", p.Now)
		}
		lines, _ := k.happened(0)
		if got := strings.Count(strings.Join(lines, "\n"), "恢復"); got != 2 {
			t.Errorf("事件要寫是恢復的，不是使用者啟動的：\n%s", strings.Join(lines, "\n"))
		}
		// 當掉的沒有被停掉，下次還是要恢復。關機時也是這個樣子
		if err := scan.Kill(k.pid("web")); err != nil {
			t.Fatal(err)
		}
		k.until("當掉", 10*time.Second, func() bool { return len(k.shop().Failures) == 1 })
	})
	run(func(k *kit) {
		k.until("當掉的也恢復", 15*time.Second, func() bool { return k.states() == "main/api=running* fix-cart/web=running*" })
	})
}

func TestReopenSkipsStopped(t *testing.T) {
	root, main, _ := shop(t)
	_, run := sessions(t, root)
	both := func(k *kit) {
		k.send("POST", "start", map[string]any{"project": k.shop().ID})
		k.until("開好", 10*time.Second, func() bool { return k.states() == "main/web=running* main/api=running*" })
	}
	run(func(k *kit) {
		id := k.addShop(main)
		both(k)
		k.send("POST", "stop", map[string]any{"project": id, "servers": []string{"web"}, "by": "Claude Code", "ours": true})
		k.send("POST", "stop", map[string]any{"project": id, "servers": []string{"api"}})
	})
	run(func(k *kit) {
		k.quiet("停掉的不能恢復")
		both(k)
		if err := scan.Kill(k.pid("web")); err != nil {
			t.Fatal(err)
		}
		k.until("當掉", 10*time.Second, func() bool { return len(k.shop().Failures) == 1 })
		k.send("DELETE", "failure/"+k.shop().Failures[0].Job, nil)
	})
	run(func(k *kit) {
		k.until("api 恢復", 15*time.Second, func() bool { return k.states() == "main/api=running*" })
		time.Sleep(time.Second)
		if got := k.states(); got != "main/api=running*" {
			t.Errorf("關閉失敗訊息代表不要了，得到 %s", got)
		}
		k.send("POST", "restart", map[string]any{"project": k.shop().ID})
		k.until("重新啟動", 10*time.Second, func() bool { return k.states() == "main/api=running*" })
	})
	run(func(k *kit) {
		k.until("重新啟動過的也要恢復", 15*time.Second, func() bool { return k.states() == "main/api=running*" })
	})
}

func TestReopenOffForgets(t *testing.T) {
	root, main, _ := shop(t)
	_, run := sessions(t, root)
	set := func(k *kit, on bool) {
		k.send("PUT", "settings", map[string]any{"askAfter": "0s", "checkEvery": "200ms", "reopen": on})
	}
	run(func(k *kit) {
		set(k, false)
		k.send("POST", "start", map[string]any{"project": k.addShop(main)})
		k.until("開好", 10*time.Second, func() bool { return k.states() == "main/web=running* main/api=running*" })
	})
	run(func(k *kit) {
		k.quiet("沒有打開設定不恢復")
		set(k, true)
	})
	run(func(k *kit) { k.quiet("很久以前的不能恢復") })
}

func TestReopenGone(t *testing.T) {
	root, main, branch := shop(t)
	_, run := sessions(t, root)
	run(func(k *kit) {
		id := k.addShop(main)
		k.send("POST", "start", map[string]any{"project": id, "copy": "fix-cart", "servers": []string{"web"}})
		k.send("POST", "start", map[string]any{"project": id, "copy": "main", "servers": []string{"api"}})
		k.until("開好", 10*time.Second, func() bool { return k.states() == "main/api=running* fix-cart/web=running*" })
	})
	for _, folder := range []string{branch, filepath.Join(main, ".git", "worktrees", "fix-cart")} {
		if err := os.RemoveAll(folder); err != nil {
			t.Fatal(err)
		}
	}
	run(func(k *kit) {
		k.until("其他的照樣恢復", 15*time.Second, func() bool { return k.states() == "main/api=running*" })
		lines, _ := k.happened(0)
		if all := strings.Join(lines, "\n"); !strings.Contains(strings.ReplaceAll(all, " ", ""), "未恢復shop的web（fix-cart）") {
			t.Errorf("事件要寫分支不見了：\n%s", all)
		}
	})
	run(func(k *kit) {
		before, _ := k.happened(0)
		k.until("只恢復還在的", 15*time.Second, func() bool { return k.states() == "main/api=running*" })
		after, _ := k.happened(0)
		if n := strings.Count(strings.Join(after, "\n"), "未恢復"); n != strings.Count(strings.Join(before, "\n"), "未恢復") {
			t.Error("說過一次就從清單拿掉")
		}
	})
}

func TestReopenLeavesUpdatesAlone(t *testing.T) {
	root, main, _ := shop(t)
	o, run := sessions(t, root)
	run(func(k *kit) {
		k.send("POST", "start", map[string]any{"project": k.addShop(main), "servers": []string{"web"}})
		k.until("開好", 10*time.Second, func() bool { return k.states() == "main/web=running*" })
	})
	put(t, o.Path(filepath.Join("update", "job.json")), `{"to":"9.9.9"}`)
	run(func(k *kit) { k.quiet("更新程式自己會開回來") })
	run(func(k *kit) {
		k.until("清單還在", 15*time.Second, func() bool { return k.states() == "main/web=running*" })
	})
}

func TestReopenKeepsOrder(t *testing.T) {
	root, main, _ := shop(t)
	_, run := sessions(t, root)
	gate := filepath.Join(t.TempDir(), "open")
	put(t, gate, "")
	run(func(k *kit) {
		id := k.addShop(main)
		k.edit(func(p *registry.Project) { p.Servers[1].Command = gated("api", gate) })
		g := k.group("網站", steps(id, map[string]int{"api": 1, "web": 2}))
		k.send("POST", "group/"+g+"/start", nil)
		k.until("開好", 10*time.Second, func() bool { return k.states() == "main/web=running* main/api=running*" })
	})
	if err := os.Remove(gate); err != nil {
		t.Fatal(err)
	}
	run(func(k *kit) {
		k.until("開始恢復", 10*time.Second, func() bool { return k.states() == "main/web=starting* main/api=starting*" })
		if web := k.server("shop", "web"); !web.Waiting || web.For != "api" {
			t.Errorf("一樣要等前一步，得到 %+v", web)
		}
		if g := k.state().Groups[0]; !g.Open {
			t.Error("群組也要是開著的")
		}
		put(t, gate, "")
		k.until("全部恢復", 15*time.Second, func() bool { return k.states() == "main/web=running* main/api=running*" })
	})
}

func TestReopenNotice(t *testing.T) {
	k, _, _ := remembered(t)
	c, p, opened := onPaper(t, k)
	c.o.UIPort = k.o.Port
	news := make(chan restored, 1)
	go c.welcome(news)
	for _, x := range []struct {
		got  restored
		want string
	}{
		{restored{Ready: 3}, "已恢復 3 個伺服器："},
		{restored{Ready: 2, Failed: []*lang.Text{lang.T("{name}的{server}", "shop", "api")}}, "已恢復 2 個伺服器，1 個失敗：shop 的 api 啟動失敗"},
		{restored{Ready: 1, Failed: []*lang.Text{lang.Raw("auth")}, Waiting: 2}, "已恢復 1 個伺服器，1 個失敗，2 個等待中：auth 啟動失敗"},
	} {
		news <- x.got
		k.until("通知 "+x.want, 3*time.Second, func() bool { text, _ := p.last(); return text == x.want })
	}
	_, click := p.last()
	if click(); len(*opened) != 1 {
		t.Errorf("點通知要打開總覽，打開了 %v", *opened)
	}
}
