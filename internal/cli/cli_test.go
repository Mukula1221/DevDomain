package cli

import (
	"bytes"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"devdomain/internal/config"
	"devdomain/internal/hostaddr"
	"devdomain/internal/testkit"
	"devdomain/internal/testkit/freeport"
)

type shell struct {
	t   *testing.T
	app *App
}

func open(t *testing.T, github http.Handler) *shell {
	t.Helper()
	t.Parallel()
	e := testkit.Open(t, github)
	testkit.Start(t, e)
	return &shell{t, &App{Engine: e, Version: "0.0.0"}}
}

func (s *shell) run(stdin string, args ...string) (code int, out, errOut string) {
	var o, e bytes.Buffer
	s.app.In, s.app.Out, s.app.Err = strings.NewReader(stdin), &o, &e
	code = s.app.Run(s.t.Context(), args)
	return code, o.String(), e.String()
}

func (s *shell) ok(args ...string) string {
	s.t.Helper()
	code, out, errOut := s.run("", args...)
	if code != 0 {
		s.t.Fatalf("devdomain %s 失敗（%d）：%s%s", strings.Join(args, " "), code, out, errOut)
	}
	return out
}

func (s *shell) fails(code int, want string, args ...string) {
	s.t.Helper()
	got, out, errOut := s.run("", args...)
	if got != code || !strings.Contains(errOut, want) {
		s.t.Errorf("devdomain %s 得到 %d %q %q；要的是 %d 和「%s」", strings.Join(args, " "), got, out, errOut, code, want)
	}
}

func (s *shell) site(key string) config.Site {
	s.t.Helper()
	x, err := s.app.Engine.Site(key)
	if err != nil {
		s.t.Fatal(err)
	}
	return x
}

func contains(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(text, w) {
			t.Errorf("少了「%s」：\n%s", w, text)
		}
	}
}

// 有開但是連不到的，要說啟動時加什麼。只是還沒開的，不用叫使用者改啟動方式。
func TestExplainReach(t *testing.T) {
	s := open(t, nil)
	hint := "--host " + hostaddr.ListenHint(false)
	got := s.app.explainReach(t.Context(), map[string]string{"localhost:5001": hostaddr.Hidden, "localhost:5002": hostaddr.Reachable, "nas:80": hostaddr.Unresolved, "old:80": hostaddr.Timeout})
	if len(got) != 3 || !strings.HasPrefix(got[0], "localhost:5001 執行中，") || !strings.Contains(got[0], hint) || !strings.Contains(got[1], "找不到 nas") || got[2] != "old:80 沒有回應。" {
		t.Errorf("得到 %q", got)
	}
}

func TestEverydayCommands(t *testing.T) {
	s := open(t, nil)
	closed := fmt.Sprint(freeport.Pick(t))
	contains(t, s.ok("list"), "尚無網域")
	contains(t, s.ok("add", "shop", closed, "name=購物網站"), "已新增 https://shop.localhost", "localhost:"+closed, "--host "+hostaddr.ListenHint(false))
	contains(t, s.ok("rule", "shop", "/api", "5000"), "/api 現在會送往 localhost:5000")
	s.ok("add", "hello", "type=respond", "body=hi")

	list := s.ok("ls")
	contains(t, list, "○ 沒有回應", "● 正常", "https://shop.localhost", "/api", "購物網站", "固定回應 200")
	if strings.Contains(list, "\x1b[") {
		t.Error("不是終端機時不能有顏色碼")
	}

	s.ok("pause", "shop")
	if !s.site("shop").Paused {
		t.Error("沒有暫停")
	}
	contains(t, s.ok("list"), "○ 已暫停")
	s.ok("start", "購物網站")
	s.ok("pause")
	contains(t, s.ok("status"), "已全部暫停", "2 個")
	contains(t, s.ok("start", "shop"), "目前已全部暫停")
	s.ok("start")
	s.ok("rule", "shop", "/api", "off")
	if n := len(s.site("shop").Rules); n != 0 {
		t.Errorf("還有 %d 條規則", n)
	}
	contains(t, s.ok("rm", "shop"), "已刪除 shop.localhost")
	s.ok("restore", "2")
	contains(t, s.ok("list"), "https://shop.localhost")
	contains(t, s.ok("history"), "刪除 shop.localhost", "還原到", "（目前）")
	contains(t, s.ok("restart"), "已重新啟動")
	contains(t, s.ok("cert"), "BEGIN CERTIFICATE")
	contains(t, s.ok("cert", "--info"), "DevDomain Local CA", "SHA-1")
	contains(t, s.ok("caddyfile"), "https://shop.localhost {")
	contains(t, s.ok("version"), "0.0.0", "v2.")
	contains(t, s.ok("help"), "add <網域> <目標>", "reset [--all]")
}

func TestMistakesAreExplained(t *testing.T) {
	s := open(t, nil)
	s.fails(2, "沒有「fly」這個指令", "fly")
	s.fails(2, "用法：devdomain add", "add")
	s.fails(1, "尚無網域", "pause", "shop")
	s.ok("add", "shop", "5173")
	s.fails(1, "目前有：shop.localhost", "pause", "nope")
	s.fails(1, "shop.localhost 已由「shop.localhost」使用", "add", "shop", "5174")
	s.fails(1, "尚未填寫目標", "add", "empty")
	s.fails(1, "可用的參數", "edit", "shop", "colour=red")
	s.fails(1, "https 僅接受 redirect、both、off", "edit", "shop", "https=maybe")
	s.fails(1, "compress 僅接受 on 或 off", "edit", "shop", "compress=大概")
	s.fails(1, "的格式應為 參數=值", "edit", "shop", "compress")
	s.fails(1, "第 1 行：Caddy 不認得「nope」", "edit", "shop", "custom=nope")
	s.fails(1, "沒有編號 99", "restore", "99")
	s.fails(1, "沒有可還原的上一版", "update", "rollback")
	s.fails(1, "這不是 DevDomain 匯出的設定檔", "import")
}

// 每一個參數都要能用指令改，而且改完讀回來是一樣的。
func TestEveryParameterCanBeSet(t *testing.T) {
	s := open(t, nil)
	s.ok("add", "shop", "5173")
	values := map[string]string{
		"name": "新名字", "domains": "shop.localhost,www.shop.localhost", "type": "proxy", "targets": "localhost:5173,localhost:5174", "scheme": "https",
		"folder": "docs", "phpRoot": "/var/www/html", "spa": "true", "browse": "true", "redirectTo": "https://a.localhost", "redirectCode": "308", "keepPath": "false",
		"body": "hi", "status": "201", "contentType": "text/html",
		"https": "both", "minTLS": "tls1.3", "hostHeader": "custom", "hostHeaderValue": "example.com", "verifyTarget": "off", "balance": "first",
		"dialTimeout": "9s", "responseTimeout": "30s", "streamCloseDelay": "1m", "compress": "false", "cors": "true", "corsOrigins": "https://a.localhost",
		"shares": "localhost:5173=3,localhost:5174=2,localhost:5174=off", "balanceKey": "who", "waitFor": "10s", "retryAfter": "3s", "maxFails": "2", "failStatus": "502 5xx",
		"healthPath": "/healthz", "healthEvery": "20s", "healthTimeout": "2s", "healthStatus": "200",
		"maxBody": "10MB", "requestHeaders": "X-A: 1; +X-B: 2; -X-C", "responseHeaders": "X-D: 4", "username": "dev", "accessLog": "false", "custom": "header X-E 5",
		"authURL": "http://localhost:9091/verify?x=1", "authHeaders": "Remote-User,X-Mail>Remote-Email", "authSkip": "/oauth2/*", "authSignIn": "/oauth2/sign_in?rd={url}",
		"mocks":   `[{"off":false,"method":"GET","path":"/a/*","status":201,"headers":[{"name":"X-F","value":"6"}],"body":"{\"a\":\"<b>\"}","base64":false,"delay":"1s"}]`,
		"network": "true", "networkDelay": "400ms", "networkJitter": "50ms", "networkDownload": "200KB", "networkUpload": "100KB", "networkFail": "5", "networkFailStatus": "503", "networkPaths": "/api/*,/img/*",
		"limit": "true", "limitCount": "10", "limitPer": "30s", "limitBy": "header", "limitHeader": "X-User", "limitPaths": "/api/*",
		"cache": "true", "cacheFor": "10m", "cacheObey": "false", "cacheLogin": "true", "cachePaths": "/api/*",
		"mirror": "true", "mirrorTarget": "localhost:5999", "mirrorTimeout": "5s", "mirrorPaths": "/api/*",
		"replace":    `[{"off":true,"from":"a","to":"b","regex":true}]`,
		"errorPages": `[{"off":false,"status":"404 5xx","path":"/404.html","body":""}]`,
	}
	x := s.site("shop")
	for _, p := range params(&x) {
		if _, ok := values[p.name]; !ok {
			t.Errorf("測試漏了參數 %s", p.name)
		}
	}
	args := []string{"edit", "shop", "password=secret"}
	for k, v := range values {
		args = append(args, k+"="+v)
	}
	s.ok(args...)
	x = s.site("shop")
	for _, p := range params(&x) {
		if p.String() != values[p.name] {
			t.Errorf("%s 讀回來是 %q，要的是 %q", p.name, p.String(), values[p.name])
		}
	}
	contains(t, s.ok("edit", "shop"), "dialTimeout", "9s", "可用的值：redirect、both、off")

	s.fails(1, "mocks 必須是 JSON 格式", "edit", "shop", "mocks=GET /a")
	s.fails(1, "limitBy 僅接受 ip、header、all", "edit", "shop", "limitBy=moon")
	if code, _, e := s.run(`[{"path":"api/orders","body":"`+strings.Repeat("長", 300)+`"}]`, "edit", "shop", "mocks=-"); code != 0 {
		t.Fatal(e)
	}
	if m := s.site("shop").Options.Mocks; len(m) != 1 || m[0].Path != "/api/orders" || m[0].Status != 200 {
		t.Errorf("沒有寫的要用預設值：%+v", m)
	}
	if shown := s.ok("edit", "shop"); !strings.Contains(shown, "/api/orders") || strings.Contains(shown, strings.Repeat("長", 200)) {
		t.Errorf("很長的清單只印開頭：%s", shown)
	}
	s.ok("edit", "shop", "mocks=", "replace=")
	if o := s.site("shop").Options; len(o.Mocks)+len(o.Replace) != 0 {
		t.Errorf("空白就是清空：%+v", o)
	}

	s.ok("settings", "logKeep=5", "protocols=h1,h2", "updateCheckHours=0")
	contains(t, s.ok("settings"), "logKeep", "h1,h2")
	s.fails(1, "logKeep 必須是數字", "settings", "logKeep=很多")
	s.ok("settings", "alertTo=slack", "alertUrl=https://hooks.example.com/secret", "alertOn=crash,down")
	if text := s.ok("settings"); strings.Contains(text, "secret") || !strings.Contains(text, "<set:") || !strings.Contains(text, "crash,down") {
		t.Errorf("通知的網址等於密碼，不能印出來：\n%s", text)
	}
	s.fails(1, "http 僅限 localhost", "settings", "alertUrl=http://hooks.example.com/secret")
}

// cmd 版沒有中間層，設定還在但是沒有作用，要說出來。
func TestCheckTellsWhatDoesNothing(t *testing.T) {
	s := open(t, nil)
	s.ok("add", "shop", "type=respond", "network=on", "cache=on", `replace=[{"from":"a","off":true}]`)
	s.ok("add", "blog", "type=respond")
	if out := s.ok("check"); strings.Contains(out, "不會生效") {
		t.Errorf("有介面的版本都有作用：%s", out)
	}
	s.app.Engine.UI = false
	out := s.ok("check")
	contains(t, out, "沒有問題", "shop.localhost 的模擬網路、快取在 cmd 版不會生效")
	if strings.Contains(out, "blog") || strings.Contains(out, "取代文字") {
		t.Errorf("沒有用到的不用說：%s", out)
	}
}

func TestTargets(t *testing.T) {
	s := open(t, nil)
	s.ok("add", "shop", "5173,5174", "balance=round_robin")
	contains(t, s.ok("target", "shop", "5174", "3"), "localhost:5174 的比重改為 3")
	contains(t, s.ok("target", "shop", "localhost:5173", "off"), "已停用 localhost:5173")
	if got := s.site("shop").Shares; got["localhost:5174"].Weight != 3 || !got["localhost:5173"].Off {
		t.Errorf("得到 %+v", got)
	}
	contains(t, s.ok("target", "shop"), "停用", "localhost:5173", "沒有回應", "3")
	s.fails(1, "請至少啟用一個目標", "target", "shop", "5174", "off")
	contains(t, s.ok("target", "shop", "5173", "on"), "已啟用")
	s.fails(1, "目前有：localhost:5173、localhost:5174", "target", "shop", "9999", "off")
	s.fails(1, "比重、on 或 off", "target", "shop", "5173", "maybe")
	s.fails(1, "的格式應為 目標=比重", "edit", "shop", "shares=5173")
	s.ok("add", "hello", "type=respond", "body=hi")
	s.fails(1, "未設定伺服器，沒有目標", "target", "hello")
}

func TestRulesWithConditions(t *testing.T) {
	s := open(t, nil)
	s.ok("add", "shop", "5173")
	s.ok("rule", "shop", "/api", "5000")
	s.ok("rule", "shop", "/api", "5001", "--when", "header X-Version is 2", "--when", "method GET POST", "--rewrite", "/v2")
	rules := s.site("shop").Rules
	if len(rules) != 2 || rules[1].Rewrite != "/v2" || len(rules[1].When) != 2 || rules[1].When[1].Value != "GET POST" {
		t.Fatalf("同一段路徑，條件不一樣要是兩條，得到 %+v", rules)
	}
	contains(t, s.ok("list"), "/api [header X-Version is 2] [method is GET POST]")
	s.ok("rule", "shop", "/api", "5002", "--when", "header X-Version is 2", "--when", "method GET POST")
	if rules = s.site("shop").Rules; len(rules) != 2 || rules[1].Targets[0] != "localhost:5002" || rules[1].Rewrite != "/v2" {
		t.Errorf("條件一樣就是改原本那條，沒有說要改的照舊，得到 %+v", rules)
	}
	s.ok("rule", "shop", "/api", "off")
	if rules = s.site("shop").Rules; len(rules) != 1 || len(rules[0].When) != 2 {
		t.Errorf("要移除沒有條件的那條，得到 %+v", rules)
	}
	s.ok("rule", "shop", "/api", "5003", "--exact")
	s.fails(1, "有多條規則", "rule", "shop", "/api", "off")
	s.ok("rule", "shop", "/api", "off", "--exact")
	s.ok("rule", "shop", "/api", "off")
	if rules = s.site("shop").Rules; len(rules) != 0 {
		t.Errorf("只剩一條時不用寫條件，得到 %+v", rules)
	}
	for _, bad := range []string{"header", "header X-A", "header X-A like 1", "ip 1 is 2"} {
		s.fails(1, "的格式應為 header X-Version is 2", "rule", "shop", "/api", "5000", "--when", bad)
	}
	s.fails(2, "--when 後面必須有內容", "rule", "shop", "/api", "5000", "--when")
}

func TestStdinResetAndTransfer(t *testing.T) {
	s := open(t, nil)
	s.ok("add", "shop", "5173")
	if code, _, e := s.run("\ufeffheader X-A 1\nheader X-B 2\n", "edit", "shop", "custom=-"); code != 0 {
		t.Fatal(e)
	}
	if got := s.site("shop").Options.Custom; got != "header X-A 1\nheader X-B 2" {
		t.Errorf("得到 %q", got)
	}
	exported := s.ok("export")
	if code, _, _ := s.run("n\n", "reset", "--all"); code != 1 {
		t.Error("沒有答應就不能重設")
	}
	s.site("shop")
	if code, _, e := s.run("y\n", "reset", "--all"); code != 0 {
		t.Fatal(e)
	}
	contains(t, s.ok("list"), "尚無網域")
	if code, out, e := s.run("\ufeff"+exported, "import"); code != 0 || !strings.Contains(out, "已匯入 1 個網域") {
		t.Fatal(out, e)
	}
	file := filepath.Join(t.TempDir(), "a.json")
	s.ok("export", file)
	contains(t, s.ok("import", file), "已匯入 1 個網域")
	s.fails(1, "no such file", "import", "/no/such/file")
	s.ok("settings", "logKeep=9")
	s.ok("reset", "--yes")
	if c, _ := s.app.Engine.Store.Load(); c.Settings.LogKeep != 3 || len(c.Sites) != 1 {
		t.Errorf("得到 %+v", c)
	}
}

func TestExportHasNoPassword(t *testing.T) {
	s := open(t, nil)
	s.ok("add", "shop", "5173", "username=demo", "password=hunter2")
	exported := s.ok("export")
	if strings.Contains(exported, "$2a$") {
		t.Errorf("匯出檔不能有密碼：%s", exported)
	}
	if _, out, _ := s.run(exported, "import"); strings.Contains(out, "暫停") || s.site("shop").Paused {
		t.Errorf("原本就有的要沿用：%s", out)
	}
	s.ok("reset", "--all", "--yes")
	_, out, _ := s.run(exported, "import")
	contains(t, out, "已匯入 1 個網域", "shop.localhost 已暫停", "密碼")
	s.fails(1, "尚未設定密碼", "start", "shop")
	s.ok("edit", "shop", "password=hunter2")
	s.ok("start", "shop")
}

func TestUpdateReminder(t *testing.T) {
	s := open(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/tag/v99.0.0", http.StatusFound)
	}))
	contains(t, s.ok("update"), "有新版 Caddy v99.0.0", "devdomain update apply")
	contains(t, s.ok("list"), "有新版 Caddy v99.0.0")
	s.ok("update", "skip")
	if strings.Contains(s.ok("list"), "v99.0.0") {
		t.Error("略過之後不能再提醒")
	}
}

func TestLogsFilterByDomain(t *testing.T) {
	s := open(t, nil)
	s.ok("add", "a", "type=respond", "https=off")
	s.ok("add", "*.b", "type=respond", "https=off")
	for _, host := range []string{"a.localhost", "x.b.localhost"} {
		req, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/from-%s", s.app.Engine.HTTPPort, host), nil)
		req.Host = host
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}
	var all string
	for range 50 {
		if all = s.ok("logs"); strings.Contains(all, "/from-x.b.localhost") {
			break
		}
	}
	contains(t, all, "/from-a.localhost", "/from-x.b.localhost", "200", "GET")
	only := s.ok("logs", "*.b.localhost", "-n", "5")
	if strings.Contains(only, "/from-a.") || !strings.Contains(only, "/from-x.b.") {
		t.Errorf("得到 %s", only)
	}
	s.fails(2, "-n 後面必須是筆數", "logs", "-n", "x")
	contains(t, s.ok("logs", "--caddy"), "INFO")
	s.fails(2, "不能跟網域一起用", "logs", "a", "--caddy")
}

func TestEnglish(t *testing.T) {
	s := open(t, nil)
	s.app.Lang = "en"
	contains(t, s.ok("list"), "No domains yet. Add one with devdomain add shop 5173.")
	contains(t, s.ok("add", "shop", "5173"), "Added https://shop.localhost:", "The target is localhost:5173.")
	contains(t, s.ok("history"), "Added shop.localhost")
	contains(t, s.ok("status"), "1, 0 paused", "Web page at http://localhost:")
	contains(t, s.ok("help"), "add <domain> <target> [name=value ...]", "Certificate and versions")
	s.fails(2, "There's no “fly” command", "fly")
	s.fails(1, "Can't find “nope”", "rm", "nope")
}

// 腳本用結束代碼判斷 Caddy 開了沒，不能靠文字，文字會換語言。
func TestQuietStatus(t *testing.T) {
	s := open(t, nil)
	if code, out, errOut := s.run("", "status", "--quiet"); code != 0 || out+errOut != "" {
		t.Errorf("Caddy 開著時得到 %d %q %q", code, out, errOut)
	}
	down := &shell{t, &App{Engine: testkit.Open(t, nil), Version: "0.0.0"}}
	if code, out, errOut := down.run("", "status", "--quiet"); code != 1 || out+errOut != "" {
		t.Errorf("Caddy 沒開時得到 %d %q %q", code, out, errOut)
	}
	s.fails(2, "status", "status", "--loud")
}
