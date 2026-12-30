package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"devdomain/internal/config"
	"devdomain/internal/events"
	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
	"devdomain/internal/reply"
	"devdomain/internal/testkit/caddylog"
)

// fakeHost 假裝是 devdomain-host，記得一個專案 shop。狀態由測試決定，收到的操作會記下來。
type fakeHost struct {
	mu    sync.Mutex
	state view.State
	asked []string                                          // 收到的操作，例如 start {"project":"p1"}
	on    map[string]func(body map[string]any) (any, error) // 收到操作時要做什麼
	tick  func()                                            // 每次有人問狀態之前
	logs  map[string]string                                 // server 的 log，用「copy/server」找

	events []events.Entry
	by     string // 最後一次是誰問的
}

func (h *fakeHost) shop() *registry.ProjectState { return &h.state.Projects[0] }

// put 改某一份的某個 server。state 是空白代表停掉了。
func (h *fakeHost) put(copy, path, state string, port int, ours bool) {
	p := h.shop()
	i := slices.IndexFunc(p.Copies, func(c registry.Copy) bool { return c.Key == copy })
	if i < 0 {
		branch := ""
		for _, f := range p.Folders {
			if f.Key == copy {
				branch = f.Branch
			}
		}
		p.Copies = append(p.Copies, registry.Copy{Key: copy, Title: registry.CopyTitle(copy).String(), Branch: branch, Domain: "shop-" + copy + ".localhost"})
		i = len(p.Copies) - 1
	}
	c := &p.Copies[i]
	c.Servers = slices.DeleteFunc(c.Servers, func(s registry.CopyServer) bool { return s.Path == path })
	if state != "" {
		x := registry.CopyServer{Path: path, State: state, Ours: ours}
		if port != 0 {
			x.Ports = []int{port}
		}
		c.Servers = append(c.Servers, x)
	}
	if len(c.Servers) == 0 {
		p.Copies = slices.Delete(p.Copies, i, i+1)
	}
}

func (h *fakeHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	action := strings.TrimPrefix(r.URL.Path, "/.devdomain/host/")
	if r.Header.Get("X-DevDomain-Token") != "secret" {
		reply.JSON(w, http.StatusForbidden, reply.Error{Message: "token 錯誤"})
		return
	}
	h.by = control.ByWho(r)
	switch action {
	case "events":
		reply.JSON(w, 200, control.Events{Entries: h.events, Next: 1})
		return
	case "state":
		if h.tick != nil {
			h.tick()
		}
		reply.JSON(w, 200, h.state)
		return
	case "log":
		q := r.URL.Query()
		text, ok := h.logs[q.Get("copy")+"/"+q.Get("server")]
		run := map[string]any{"id": "r1", "copy": q.Get("copy"), "started": "2026-12-27T14:03:00+08:00", "title": registry.CopyTitle(q.Get("copy")).String(), "active": true}
		if !ok {
			reply.JSON(w, 200, map[string]any{"runs": []any{}, "run": "", "text": ""})
			return
		}
		reply.JSON(w, 200, map[string]any{"runs": []any{run}, "run": "r1", "text": text})
		return
	case "locate":
		var b struct{ Folder string }
		json.NewDecoder(r.Body).Decode(&b)
		copy, known := map[string]string{`C:\work\shop`: "main", `C:\work\shop-fix-cart`: "fix-cart", `C:\work\shop-new`: "new"}[b.Folder]
		if !known {
			reply.JSON(w, 409, reply.Error{Message: "other 不在清單中。在伺服器的資料夾執行 devdomain run npm run dev"})
			return
		}
		reply.JSON(w, 200, map[string]string{"project": "p1", "copy": copy})
		return
	}
	raw, _ := io.ReadAll(r.Body)
	h.asked = append(h.asked, action+" "+string(raw))
	var body map[string]any
	json.Unmarshal(raw, &body)
	do := h.on[action]
	if do == nil {
		reply.JSON(w, 409, reply.Error{Message: "測試沒有準備 " + action})
		return
	}
	out, err := do(body)
	if err != nil {
		reply.JSON(w, 409, reply.Error{Code: "failed", Message: err.Error()})
		return
	}
	reply.JSON(w, 200, out)
}

// started 是啟動之後的回答。
func (h *fakeHost) started(servers ...string) view.StartAnswer {
	return view.StartAnswer{State: h.state, Started: servers, Also: []string{}, Skipped: []reply.Error{}}
}

func openAssistant(t *testing.T) (*client, *fakeHost) {
	c := open(t, nil)
	h := &fakeHost{on: map[string]func(map[string]any) (any, error){}, logs: map[string]string{}, state: view.State{HTTPSPort: 443, State: registry.State{Projects: []registry.ProjectState{{
		Project: registry.Project{ID: "p1", Name: "shop", Folder: `C:\work\shop`, Servers: []registry.Server{{Path: "web", Front: true, Port: 3000}, {Path: "api", Label: "api", Port: 5000}}},
		Now:     "main", Folders: []registry.Folder{{Key: "main", Title: "主資料夾", Branch: "develop"}, {Key: "fix-cart", Title: "fix-cart", Branch: "fix/cart"}},
	}}}}}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	u, _ := url.Parse(server.URL)
	c.s.Engine.HostPort, _ = strconv.Atoi(u.Port())
	c.s.Engine.HostToken, c.s.Engine.MCPWait, c.s.Engine.MCPMaxText = "secret", 5*time.Second, 20_000
	return c, h
}

// tool 呼叫一個功能，回傳 AI 看到的文字。
func (c *client) tool(name string, args map[string]any) (text string, failed bool) {
	c.t.Helper()
	w := c.send("POST", "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}}, "User-Agent", "claude-code/2.1 (cli)")
	body := w.Body.String()
	if strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") {
		parts := strings.Split(strings.TrimSpace(body), "data: ")
		body = parts[len(parts)-1]
	}
	var got struct {
		Result struct {
			Content []struct{ Text string }
			IsError bool
		}
		Error *struct{ Message string }
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil || got.Error != nil || len(got.Result.Content) != 1 {
		c.t.Fatalf("%s 得到 %d %s", name, w.Code, w.Body)
	}
	return got.Result.Content[0].Text, got.Result.IsError
}

// good、bad 檢查做到了還是做不到，還有 AI 看到的文字。texts 開頭是 ! 的代表不能出現。
func (c *client) good(name string, args map[string]any, texts ...string) string {
	c.t.Helper()
	return c.check(false, name, args, texts)
}

func (c *client) bad(name string, args map[string]any, texts ...string) string {
	c.t.Helper()
	return c.check(true, name, args, texts)
}

func (c *client) check(wantFail bool, name string, args map[string]any, texts []string) string {
	c.t.Helper()
	got, failed := c.tool(name, args)
	if failed != wantFail {
		c.t.Errorf("%s %v 有沒有失敗得到 %v：\n%s", name, args, failed, got)
	}
	for _, x := range texts {
		if text, not := strings.CutPrefix(x, "!"); not == strings.Contains(got, text) {
			c.t.Errorf("%s %v 的內容不對（%q）：\n%s", name, args, x, got)
		}
	}
	return got
}

type args = map[string]any

func TestAssistantList(t *testing.T) {
	c, h := openAssistant(t)
	h.put("fix-cart", "web", "running", 53211, true)
	h.shop().Failures = []registry.Failure{{Copy: "main", Path: "api", Code: 1, Lines: []string{"cannot connect password=hunter2", "exit"}}}
	other := registry.ProjectState{Project: registry.Project{ID: "p2", Name: "blog", Off: true}, Now: "main"}
	h.state.Projects = append(h.state.Projects, other)

	var got struct{ Projects []view.Project }
	c.good("list_projects", nil, "!containers") // 沒有打開這個功能
	h.state.Containers = []registry.Container{{Name: "blog-web-1", Image: "nginx", Domain: "web.blog.localhost", Port: 8080, Running: true}}
	c.good("list_projects", args{"folder": `C:\work\shop-fix-cart`}, "!web.blog")
	text := c.good("list_projects", nil, "<已遮蔽:密鑰>", "!hunter2", `"containers":[{"name":"blog-web-1","image":"nginx","url":"https://web.blog.localhost","port":8080,"running":true}]`)
	if err := json.Unmarshal([]byte(text), &got); err != nil || len(got.Projects) != 2 {
		t.Fatalf("%v：%s", err, text)
	}
	shop := got.Projects[0]
	if shop.URL != "https://shop.localhost" || shop.Copies[0].URL != "https://shop-fix-cart.localhost" || shop.Copies[0].Servers[0].Port != 53211 || len(shop.Startable) != 2 || shop.Failures[0].Server != "api" || !got.Projects[1].Paused {
		t.Errorf("得到 %s", text)
	}
	if text = c.good("list_projects", args{"folder": `C:\work\shop-fix-cart`}, "shop"); strings.Contains(text, "blog") {
		t.Errorf("只要那一個專案：%s", text)
	}
	c.bad("list_projects", args{"folder": `C:\work\other`}, "不在清單中", "devdomain run npm run dev")
	h.state.Projects = nil
	c.good("list_projects", nil, `"projects":[]`, "web.blog.localhost")
	h.state.Containers = nil
	c.good("list_projects", nil, "還沒有任何專案", "start_server")
}

func TestAssistantStart(t *testing.T) {
	c, h := openAssistant(t)
	polls := 0
	h.on["start"] = func(body map[string]any) (any, error) {
		h.put("fix-cart", "web", "starting", 0, true)
		h.put("fix-cart", "api", "starting", 0, true)
		polls = 0
		a := h.started("web", "api")
		a.Also, a.Skipped = []string{"auth"}, []reply.Error{{Message: "search 未一起啟動：不知道怎麼啟動"}}
		return a, nil
	}
	h.tick = func() {
		if polls++; polls == 2 && view.StateOf(*h.shop(), "fix-cart", "web") == "starting" {
			h.put("fix-cart", "web", "running", 53211, true)
			h.put("fix-cart", "api", "running", 53212, true)
		}
	}
	folder := args{"folder": `C:\work\shop-fix-cart`}
	c.good("start_server", folder, "shop 的 fix-cart", "可以用了", "web：https://shop-fix-cart.localhost", "http://localhost:53211", "api：https://api.shop-fix-cart.localhost", "http://localhost:53212", "auth", "search 未一起啟動")
	if len(h.asked) != 1 || !strings.Contains(h.asked[0], `"copy":"fix-cart"`) || !strings.Contains(h.asked[0], `"by":"claude-code"`) || strings.Contains(h.asked[0], `"use":true`) {
		t.Errorf("送出的操作不對：%v", h.asked)
	}
	// 再呼叫一次不能多開一個
	c.good("start_server", folder, "本來就在跑", "https://shop-fix-cart.localhost")
	c.good("start_server", args{"project": "shop", "copy": "fix/cart", "server": "web"}, "本來就在跑", "!api：")
	if len(h.asked) != 1 {
		t.Errorf("已經在跑還是送了啟動：%v", h.asked)
	}
	// 正在啟動的接著等
	h.put("fix-cart", "web", "starting", 0, true)
	polls = 0
	c.good("start_server", folder, "可以用了", "http://localhost:53211")
	if len(h.asked) != 1 {
		t.Errorf("正在啟動還是送了啟動：%v", h.asked)
	}
}

// 剛建好的 worktree，要過幾秒才會出現在清單上。AI 建好就會馬上用。
func TestAssistantNewWorktree(t *testing.T) {
	c, h := openAssistant(t)
	h.on["start"] = func(map[string]any) (any, error) {
		h.put("new", "web", "running", 53213, true)
		return h.started("web"), nil
	}
	c.good("start_server", args{"folder": `C:\work\shop-new`}, "shop 的 new", "https://shop-new.localhost")
}

// 兩個對話同時啟動同一份，只能開一個，兩邊都要拿到網址。
func TestAssistantStartTogether(t *testing.T) {
	c, h := openAssistant(t)
	ready := 0
	h.on["start"] = func(map[string]any) (any, error) {
		if view.StateOf(*h.shop(), "main", "web") != "" {
			return nil, fmt.Errorf("shop 都已在執行（主資料夾）")
		}
		h.put("main", "web", "starting", 0, true)
		h.put("main", "api", "starting", 0, true)
		return h.started("web", "api"), nil
	}
	h.tick = func() {
		if view.StateOf(*h.shop(), "main", "web") == "starting" {
			if ready++; ready > 4 {
				h.put("main", "web", "running", 53211, true)
				h.put("main", "api", "running", 53212, true)
			}
		}
	}
	var wait sync.WaitGroup
	for range 3 {
		wait.Go(func() {
			c.good("start_server", args{"project": "shop"}, "https://shop-main.localhost", "http://localhost:53211")
		})
	}
	wait.Wait()
}

func TestAssistantStartProblems(t *testing.T) {
	c, h := openAssistant(t)
	folder := args{"folder": `C:\work\shop`}

	// 一個好了，一個失敗
	h.on["start"] = func(map[string]any) (any, error) {
		h.put("main", "web", "running", 53211, true)
		h.shop().Failures = []registry.Failure{{Copy: "main", Path: "api", Code: 3, Log: true, Lines: []string{"error CS1002: ; expected", "ConnectionString=Server=db;Password=hunter2"}}}
		return h.started("web", "api"), nil
	}
	c.bad("start_server", folder, "api 啟動失敗（結束代碼 3）", "CS1002", "read_server_log", "https://shop-main.localhost", "!hunter2")

	// 使用者在等的時候按了停止
	h.shop().Failures, h.shop().Copies = nil, nil
	h.on["start"] = func(map[string]any) (any, error) {
		h.put("main", "web", "starting", 0, true)
		return h.started("web"), nil
	}
	h.tick = func() { h.put("main", "web", "", 0, true) }
	begin := time.Now()
	c.bad("start_server", args{"project": "shop", "server": "web"}, "停掉了")
	if time.Since(begin) > 3*time.Second {
		t.Errorf("要馬上知道，等了 %s", time.Since(begin))
	}

	// 太久還沒好
	h.tick = nil
	c.s.Engine.MCPWait = 300 * time.Millisecond
	c.good("start_server", args{"project": "shop", "server": "web"}, "還在啟動：web。", "再呼叫一次")

	// 一個還沒好，另一個已經失敗了
	h.shop().Copies = nil
	h.on["start"] = func(map[string]any) (any, error) {
		h.put("main", "web", "starting", 0, true)
		h.shop().Failures = []registry.Failure{{Copy: "main", Path: "api", Code: 1}}
		return h.started("web", "api"), nil
	}
	c.bad("start_server", folder, "還在啟動：web", "api 啟動失敗（結束代碼 1）", "!：\n  \n")
	h.shop().Failures = nil

	// 有一個本來就在跑，另一個不能啟動
	h.shop().Copies = nil
	h.put("main", "web", "running", 53211, false)
	h.on["start"] = func(map[string]any) (any, error) {
		return nil, fmt.Errorf("尚未設定 api 的啟動指令")
	}
	c.good("start_server", folder, "本來就在跑", "http://localhost:53211", "尚未設定 api 的啟動指令")
	c.bad("start_server", args{"project": "shop", "server": "api"}, "尚未設定 api 的啟動指令", "!53211")
}

// AI 工具中途斷線，就不用再一直問狀態。
// 前一步失敗了，等到時間到也不會好。
func TestAssistantStuck(t *testing.T) {
	c, h := openAssistant(t)
	h.on["start"] = func(map[string]any) (any, error) {
		h.put("main", "web", "starting", 0, true)
		h.put("main", "api", "running", 53212, true)
		web := &h.shop().Copies[0].Servers[0]
		web.Waiting, web.Stuck, web.For = true, true, "auth"
		return h.started("web", "api"), nil
	}
	begin := time.Now()
	c.bad("start_server", args{"project": "shop"}, "web 尚未啟動，auth 啟動失敗", "read_server_log", "https://api.shop-main.localhost", "!還在啟動")
	if took := time.Since(begin); took > 3*time.Second {
		t.Errorf("要馬上回答，等了 %s", took)
	}
}

func TestAssistantGone(t *testing.T) {
	c, h := openAssistant(t)
	h.on["start"] = func(map[string]any) (any, error) {
		h.put("main", "web", "starting", 0, true)
		return h.started("web"), nil
	}
	var asked atomic.Int32
	h.tick = func() { asked.Add(1) }
	ctx, cancel := context.WithTimeout(t.Context(), 600*time.Millisecond)
	defer cancel()
	call := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"start_server","arguments":{"project":"shop"}}}`
	c.h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "http://localhost:8900/mcp", strings.NewReader(call)).WithContext(ctx))
	time.Sleep(400 * time.Millisecond) // 等最後一次問完
	before := asked.Load()
	time.Sleep(700 * time.Millisecond)
	if now := asked.Load(); before < 2 || now != before {
		t.Errorf("斷線之後還在問：%d → %d", before, now)
	}
}

func TestAssistantStop(t *testing.T) {
	c, h := openAssistant(t)
	h.on["stop"] = func(body map[string]any) (any, error) {
		for _, x := range body["servers"].([]any) {
			h.put("fix-cart", x.(string), "", 0, false)
		}
		return h.state, nil
	}
	h.put("fix-cart", "web", "running", 53211, true)
	h.put("fix-cart", "api", "running", 5000, false) // 例如從 Visual Studio 開的
	c.good("stop_server", args{"folder": `C:\work\shop-fix-cart`}, "停掉了 shop 的 fix-cart：web。", "api 是在別的地方開的", "使用者自己停")
	if len(h.asked) != 1 || !strings.Contains(h.asked[0], `"servers":["web"]`) || !strings.Contains(h.asked[0], `"ours":true`) || !strings.Contains(h.asked[0], `"by":"claude-code"`) {
		t.Errorf("只能停從 DevDomain 啟動的，送出 %v", h.asked)
	}
	c.bad("stop_server", args{"project": "shop", "copy": "fix-cart"}, "shop 的 fix-cart 的 api 不是從 DevDomain 啟動的", "使用者")
	c.bad("stop_server", args{"project": "shop", "copy": "fix-cart", "server": "web"}, "shop 的 fix-cart 的 web 沒有在跑")
	c.bad("stop_server", args{"project": "shop"}, "「main」未執行")
	if len(h.asked) != 1 {
		t.Errorf("做不到的不能送出去：%v", h.asked)
	}
}

func TestAssistantRestart(t *testing.T) {
	c, h := openAssistant(t)
	h.put("main", "web", "running", 53211, true)
	h.on["restart"] = func(map[string]any) (any, error) {
		h.put("main", "web", "running", 53999, true)
		return h.started("web"), nil
	}
	c.good("restart_server", args{"project": "shop"}, "重新啟動好了", "http://localhost:53999")
	if !strings.Contains(h.asked[0], `"by":"claude-code"`) {
		t.Errorf("送出 %v", h.asked)
	}
	h.put("main", "web", "running", 53211, false)
	c.bad("restart_server", args{"project": "shop"}, "不是從 DevDomain 啟動的")
	c.bad("restart_server", args{"project": "shop", "copy": "fix-cart"}, "「fix-cart」未執行")
}

func TestAssistantSwitch(t *testing.T) {
	c, h := openAssistant(t)
	h.put("fix-cart", "web", "running", 53211, true)
	h.on["use"] = func(body map[string]any) (any, error) {
		if body["copy"] != "fix-cart" {
			return nil, fmt.Errorf("主資料夾 沒有執行中，先把 server 開起來")
		}
		return h.state, nil
	}
	c.good("switch_copy", args{"project": "shop", "copy": "fix/cart"}, "https://shop.localhost", "fix-cart", "重新整理")
	c.bad("switch_copy", args{"project": "shop", "copy": "main"}, "「main」未執行", "fix-cart")
	c.bad("switch_copy", args{"project": "shop"}, "copy")
}

func TestAssistantLog(t *testing.T) {
	c, h := openAssistant(t)
	c.good("read_server_log", args{"project": "shop"}, "還沒有 log", "原本開伺服器的視窗")
	var lines []string
	for i := range 300 {
		lines = append(lines, fmt.Sprintf("第 %d 行 GET /cart 200", i))
	}
	h.logs["main/web"] = strings.Join(lines, "\n") + "\ntoken=abcdef123456\nERROR 找不到商品\n"
	h.logs["main/api"] = "後端的 log\n"
	c.good("read_server_log", args{"folder": `C:\work\shop`}, "web", "api", "後端的 log", "第 299 行", "token=<已遮蔽:密鑰>", "!abcdef123456", "!第 100 行", "還在跑")
	text := c.good("read_server_log", args{"project": "shop", "server": "web", "lines": 2}, "ERROR 找不到商品", "!第 299 行", "!後端的 log")
	if strings.Count(strings.TrimSpace(text), "\n") != 2 { // 第一行說明是哪個 server
		t.Errorf("要兩行，得到 %q", text)
	}
	c.good("read_server_log", args{"project": "shop", "server": "web", "search": "error"}, "ERROR 找不到商品", "!第 299 行")
	c.good("read_server_log", args{"project": "shop", "server": "web", "search": "沒有這種字"}, "沒有符合")

	c.s.Engine.MCPMaxText = 1000
	h.logs["main/web"] = strings.Repeat("前面的內容", 3000) + "最後面"
	text = c.good("read_server_log", args{"project": "shop", "server": "web"}, "最後面")
	if n := utf8.RuneCountInString(text); n > 1100 || !utf8.ValidString(text) {
		t.Errorf("超過上限或切壞了：%d 個字，%v", n, utf8.ValidString(text))
	}
	c.good("read_server_log", args{"project": "shop", "copy": "fix-cart"}, "fix-cart", "還沒有 log")
}

func TestAssistantRequests(t *testing.T) {
	c, h := openAssistant(t)
	c.good("read_requests", nil, "沒有符合", "https 網域")
	var log strings.Builder
	for i, x := range []struct {
		host, uri string
		status    int
	}{
		{"shop.localhost", "/", 200}, {"api.shop.localhost", "/cart?id=3&access_token=abcdef123456", 500}, {"shop-fix-cart.localhost", "/cart", 404},
		{"shop-admin.localhost", "/admin", 500}, {"static.localhost:443", "/logo.png", 200}, {"mine.localhost", "/broken", 500},
	} {
		b, _ := json.Marshal(args{"ts": 1766822400 + float64(i), "request": args{"host": x.host, "method": "GET", "uri": x.uri}, "status": x.status, "duration": 0.0123, "size": 10})
		log.Write(append(b, '\n'))
	}
	if err := os.WriteFile(filepath.Join(c.s.Engine.LogDir(), "access.log"), []byte(log.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	c.good("read_requests", nil, "GET  shop.localhost/  12 ms", "500  GET  api.shop.localhost/cart", "id=3", "access_token=<已遮蔽:密鑰>", "!abcdef123456", "static.localhost/logo.png")
	c.good("read_requests", args{"folder": `C:\work\shop`}, "  shop.localhost/", "api.shop.localhost", "!shop-admin", "!static", "!shop-fix-cart")
	c.good("read_requests", args{"project": "shop"}, "  shop.localhost/", "shop-fix-cart.localhost", "!shop-admin", "!static")
	mine := site("mine")
	mine.Type, mine.Project, mine.Server = config.TypeProject, h.shop().ID, "web"
	c.want(c.send("POST", "/api/sites", map[string]any{"site": mine}), 200, nil)
	c.good("read_requests", args{"project": "shop"}, "mine.localhost/broken") // 使用者自己取的網域也算
	c.good("read_requests", args{"project": "shop", "copy": "fix/cart"}, "shop-fix-cart.localhost/cart", "!api.shop.localhost", "!mine.localhost")
	c.good("read_requests", args{"domain": "https://static.localhost"}, "logo.png", "!shop")
	c.good("read_requests", args{"errors_only": true}, "500", "404", "!logo.png")
	c.good("read_requests", args{"search": "CART", "lines": 1}, "shop-fix-cart", "!api.shop")
	c.good("read_requests", args{"search": "access_token"}, "api.shop.localhost/cart")
	c.good("read_requests", args{"search": "abcdef"}, "沒有符合") // 遮掉的內容不能用搜尋試出來

	caddylog.Append(t, c.s.Engine.AccessLog(),
		caddylog.Line(time.Now(), "shop.localhost", "/slow", 200, 1234, map[string]any{"dd_up": fmt.Sprintf("127.0.0.1:%d", c.s.Engine.HostPort), "dd_at": "localhost:53211; branch=fix-cart"}),
		caddylog.Line(time.Now(), "blog.localhost", "/", 502, 2, map[string]any{"dd_page": "stopped"}),
		caddylog.Line(time.Now(), "blog.localhost", "/big", 413, 2, map[string]any{"dd_up": "nas.local:80", "dd_err": "http: request body too large"}),
		caddylog.Line(time.Now(), "blog.localhost", "/events", 200, 0, nil))
	c.good("read_requests", args{"slower_than": 1000}, "shop.localhost/slow  1234 ms  → localhost:53211 fix-cart", "!blog")
	c.good("read_requests", args{"domain": "blog.localhost"}, "/  2 ms  （伺服器未執行）", "/big  2 ms  → nas.local:80  （http: request body too large）", "/events  傳到一半斷線")
	c.bad("read_requests", args{"slower_than": -1}, "slower_than")

	// devdomain-host 沒開時，不用查專案的照樣看得到
	c.s.Engine.HostPort = 1
	c.good("read_requests", nil, "  shop.localhost/")
	c.bad("read_requests", args{"project": "shop"}, "devdomain up")
}

func TestAssistantEvents(t *testing.T) {
	c, h := openAssistant(t)
	at := time.Now()
	h.events = []events.Entry{
		{At: at, Kind: events.Started, Text: "啟動 shop 的 web", By: "ai:claude-code", Project: "p1"},
		{At: at.Add(time.Second), Kind: events.Crashed, Text: "shop 的 web 異常停止（結束代碼 1）token=abcdef123456", Bad: true, Project: "p1"},
		{At: at.Add(2 * time.Second), Kind: events.Added, Text: "新增專案 blog", By: events.Web, Project: "p2"},
	}
	mine := site("mine")
	mine.Type, mine.Project, mine.Server = config.TypeProject, h.shop().ID, "web"
	c.want(c.send("POST", "/api/sites", map[string]any{"site": mine}), 200, nil)
	c.good("read_events", nil, "啟動 shop 的 web（claude-code）", "異常停止（結束代碼 1）", "<已遮蔽:密鑰>", "!abcdef123456", "新增專案 blog（網頁）", "新增 mine.localhost（網頁）")
	c.good("read_events", args{"project": "shop"}, "shop 的 web", "mine.localhost", "!blog", "!Caddy")
	c.good("read_events", args{"errors_only": true}, "異常停止", "!啟動 shop")
	c.good("read_events", args{"search": "BLOG", "lines": 1}, "新增專案 blog", "!shop")
	c.good("read_events", args{"search": "abcdef"}, "沒有符合")
	c.bad("read_events", args{"lines": -1}, "lines")
	if h.by != "ai:claude-code" {
		t.Errorf("要說是哪個 AI 工具問的：%q", h.by)
	}
	c.s.Engine.HostPort = 1
	c.good("read_events", nil, "新增 mine.localhost", "!shop 的 web") // 連不到電腦時，這邊的照樣看得到
}

func TestAssistantRefuses(t *testing.T) {
	c, h := openAssistant(t)
	c.bad("start_server", nil, "folder", "project")
	c.bad("start_server", args{"project": "nope"}, "找不到「nope」", "shop")
	c.bad("start_server", args{"project": "shop", "copy": "nope"}, "沒有「nope」", "fix-cart")
	c.bad("start_server", args{"project": "shop", "server": "nope"}, "web、api")
	c.bad("start_server", args{"project": "shop", "command": "calc.exe"}, "command") // 不能指定要執行什麼
	c.bad("read_server_log", args{"project": "shop", "lines": "多"}, "參數不對")
	c.bad("read_server_log", args{"project": "shop", "lines": -1}, "lines")
	h.shop().Off = true
	h.put("main", "web", "running", 53211, true)
	c.bad("start_server", args{"project": "shop"}, "shop 暫停中", "請使用者", "「恢復」", "!本來就在跑") // 網址打不開，不能說好了
	c.bad("read_requests", args{"copy": "fix-cart"}, "project")

	for name, headers := range map[string][]string{
		"別的網站送來的": {"Sec-Fetch-Site", "cross-site", "Origin", "https://evil.test"}, "別的本機網域送來的": {"Sec-Fetch-Site", "same-site", "Origin", "https://shop.localhost"}, "網域指到本機": {"Host", "evil.test"},
	} {
		if w := c.send("POST", "/mcp", args{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}, headers...); w.Code != http.StatusForbidden {
			t.Errorf("%s得到 %d", name, w.Code)
		}
	}
	if w := c.send("GET", "/mcp", nil); w.Code != 405 {
		t.Errorf("GET 得到 %d", w.Code)
	}
	c.s.Engine.HostPort, c.s.Engine.HostOS = 1, "windows"
	for _, name := range []string{"list_projects", "start_server", "stop_server", "restart_server", "read_server_log"} {
		args := args{"project": "shop"}
		if name == "list_projects" {
			args = nil
		}
		c.bad(name, args, `.\devdomain up`, "使用者")
	}
	c.s.Engine.HostToken = ""
	c.bad("list_projects", nil, "devdomain up")
}

func TestAssistantRules(t *testing.T) {
	c, _ := openAssistant(t)
	var got struct {
		Result struct {
			Instructions string
			ServerInfo   struct{ Name, Version string }
			Tools        []struct {
				Name, Title, Description string
				InputSchema              struct {
					Properties           map[string]struct{ Description string }
					AdditionalProperties *bool
				}
				Annotations struct{ ReadOnlyHint, DestructiveHint bool }
				Meta        map[string]any `json:"_meta"`
			}
		}
	}
	c.want(c.send("POST", "/mcp", args{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": args{"protocolVersion": "2025-11-25"}}), 200, &got)
	rules := got.Result.Instructions
	if n := utf8.RuneCountInString(rules); n == 0 || n > 800 {
		t.Errorf("規則有 %d 個字，每個對話都會帶著，最多 800", n)
	}
	if got.Result.ServerInfo.Name != "devdomain" || got.Result.ServerInfo.Version != "0.0.0" {
		t.Errorf("得到 %+v", got.Result.ServerInfo)
	}
	// 使用者平常說的話要對得上，也要說清楚不要用 AI 工具自己的方式開
	for _, word := range []string{"啟動伺服器", "start_server", "npm run dev", "preview_start", "launch.json", "使用者說停"} {
		if !strings.Contains(rules, word) {
			t.Errorf("規則沒有提到「%s」", word)
		}
	}
	c.want(c.send("POST", "/mcp", args{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}), 200, &got)
	if about := got.Result.Tools[1].Description; !strings.Contains(about, "啟動伺服器") {
		t.Errorf("start_server 的說明是 %s", about)
	}
	var names, asks, reads []string
	for _, x := range got.Result.Tools {
		names = append(names, x.Name)
		if x.Meta["anthropic/requiresUserInteraction"] == true {
			asks = append(asks, x.Name)
		}
		if x.Annotations.ReadOnlyHint {
			reads = append(reads, x.Name)
		}
		if x.Title == "" || !strings.Contains(x.Description, "Use when") || x.InputSchema.AdditionalProperties == nil || *x.InputSchema.AdditionalProperties {
			t.Errorf("%s 的說明不完整：%+v", x.Name, x)
		}
		for p, about := range x.InputSchema.Properties {
			if about.Description == "" {
				t.Errorf("%s 的 %s 沒有說明", x.Name, p)
			}
		}
	}
	if fmt.Sprint(names) != "[list_projects start_server stop_server restart_server read_server_log read_requests read_captures read_events read_mail switch_copy]" || fmt.Sprint(asks) != "[switch_copy]" || fmt.Sprint(reads) != "[list_projects read_server_log read_requests read_captures read_events read_mail]" {
		t.Errorf("得到 %v %v %v", names, asks, reads)
	}
	for _, word := range strings.FieldsFunc(rules, func(r rune) bool { return (r < 'a' || r > 'z') && r != '_' }) {
		if strings.Contains(word, "_") && !slices.Contains(names, word) && word != "preview_start" {
			t.Errorf("規則提到沒有的功能 %s", word)
		}
	}
}
