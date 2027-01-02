package config

import (
	"encoding/json"
	"strings"
	"testing"
)

// 專案和別的類型一樣，要選好才能存。
func TestProjectType(t *testing.T) {
	c := Default()
	s := NewSite()
	s.Domains, s.Type = []string{"shop"}, TypeProject
	c.Sites = []Site{s}
	Normalize(&c)
	if ps := Validate(c, Ports{80, 443, 8900}); len(ps) != 1 || ps[0].Field != "project" {
		t.Errorf("得到 %v", ps)
	}
	c.Sites[0].Project, c.Sites[0].Server = "ab12cd34", "web"
	if ps := Validate(c, Ports{80, 443, 8900}); len(ps) != 0 {
		t.Errorf("得到 %v", ps)
	}
}

func TestNormalizeDomain(t *testing.T) {
	good := map[string]string{
		"shop":                          "shop.localhost",
		"Shop.Localhost":                "shop.localhost",
		"https://Shop.localhost/":       "shop.localhost",
		"https://shop.localhost:8443/x": "shop.localhost",
		"  shop.localhost.  ":           "shop.localhost",
		"*.shop.localhost":              "*.shop.localhost",
		"*.shop":                        "*.shop.localhost",
		"api.shop.test":                 "api.shop.test",
		"localhost":                     "localhost",
	}
	for in, want := range good {
		got, err := NormalizeDomain(in)
		if err != nil || got != want {
			t.Errorf("NormalizeDomain(%q) = %q, %v；要的是 %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "  ", "商店.localhost", "a b", "-a.localhost", "a..b", "a_b.localhost", "shop.*.localhost", "*", "192.168.0.1", strings.Repeat("a", 64) + ".localhost"} {
		if got, err := NormalizeDomain(in); err == nil {
			t.Errorf("NormalizeDomain(%q) 應該報錯，卻回傳 %q", in, got)
		}
	}
}

func TestParseTarget(t *testing.T) {
	for _, in := range []string{"5173", ":5173", "localhost:5173", "LOCALHOST:5173", "http://localhost:5173/", "127.0.0.1:5173", "[::1]:5173", "0.0.0.0:5173", "ws://localhost:5173", "host.docker.internal:5173"} {
		got, err := ParseTarget(in)
		if err != nil {
			t.Errorf("ParseTarget(%q) 不應該報錯：%v", in, err)
			continue
		}
		if got.String() != "localhost:5173" || !got.Local {
			t.Errorf("ParseTarget(%q) = %s local=%v；要的是 localhost:5173 local=true", in, got, got.Local)
		}
	}

	cases := []struct {
		in, want, scheme string
		local            bool
	}{
		{"https://localhost:7001", "localhost:7001", "https", true},
		{"https://api.example.com", "api.example.com:443", "https", false},
		{"http://api.example.com", "api.example.com:80", "http", false},
		{"my-container:8080", "my-container:8080", "", false},
		{"192.168.1.20:3000", "192.168.1.20:3000", "", false},
		{"[fe80::1]:3000", "[fe80::1]:3000", "", false},
	}
	for _, c := range cases {
		got, err := ParseTarget(c.in)
		if err != nil || got.String() != c.want || got.Scheme != c.scheme || got.Local != c.local {
			t.Errorf("ParseTarget(%q) = %s scheme=%q local=%v err=%v", c.in, got, got.Scheme, got.Local, err)
		}
	}

	for _, in := range []string{"", "localhost", "localhost:5173/app", "localhost:0", "localhost:99999", "ftp://localhost:21", "local host:80", "a{b}:80", "api.example.com"} {
		if got, err := ParseTarget(in); err == nil {
			t.Errorf("ParseTarget(%q) 應該報錯，卻回傳 %s", in, got)
		}
	}
}

func site(domain, target string) Site {
	s := NewSite()
	s.ID = "id-" + domain
	s.Domains = []string{domain}
	s.Targets = []string{target}
	return s
}

func check(t *testing.T, sites ...Site) Problems {
	t.Helper()
	c := Default()
	c.Sites = sites
	Normalize(&c)
	return Validate(c, Ports{HTTP: 80, HTTPS: 443, UI: 8900})
}

func TestNormalizeTidiesPastedValues(t *testing.T) {
	c := Default()
	s := site("https://Shop.localhost/", "https://localhost:7001/")
	s.Rules = []Rule{{Path: "api/*", Action: Action{Type: TypeProxy, Targets: []string{"5000"}}}}
	s.Options.MaxBody = "10 mb"
	c.Sites = []Site{s}
	Normalize(&c)

	got := c.Sites[0]
	if got.Domains[0] != "shop.localhost" {
		t.Errorf("網域 = %q", got.Domains[0])
	}
	if got.Targets[0] != "localhost:7001" || got.Scheme != "https" {
		t.Errorf("目標 = %q scheme=%q", got.Targets[0], got.Scheme)
	}
	if got.Rules[0].Path != "/api" || got.Rules[0].Targets[0] != "localhost:5000" || got.Rules[0].Scheme != "http" {
		t.Errorf("路徑規則 = %+v", got.Rules[0])
	}
	if got.Options.MaxBody != "10MB" {
		t.Errorf("上傳大小上限 = %q", got.Options.MaxBody)
	}
	if p := Validate(c, Ports{HTTP: 80, HTTPS: 443, UI: 8900}); len(p) != 0 {
		t.Errorf("整理過後應該沒有問題：%v", p)
	}
}

func TestValidateReportsSiteAndField(t *testing.T) {
	bad := func(edit func(*Site)) Site {
		s := site("shop.localhost", "5173")
		edit(&s)
		return s
	}
	cases := []struct {
		name  string
		site  Site
		field string
	}{
		{"沒有網域", bad(func(s *Site) { s.Domains = nil }), "domains"},
		{"網域格式不對", bad(func(s *Site) { s.Domains = []string{"商店"} }), "domains"},
		{"保留網域", bad(func(s *Site) { s.Domains = []string{"devdomain.localhost"} }), "domains"},
		{"沒有目標", bad(func(s *Site) { s.Targets = nil }), "targets"},
		{"目標是自己", bad(func(s *Site) { s.Targets = []string{"localhost:443"} }), "targets"},
		{"目標混用 http 和 https", bad(func(s *Site) { s.Targets = []string{"http://localhost:1", "https://localhost:2"} }), "targets"},
		{"類型錯誤", bad(func(s *Site) { s.Type = "ftp" }), "type"},
		{"資料夾跑到外面", bad(func(s *Site) { s.Type = TypeFiles; s.Folder = "../etc" }), "folder"},
		{"轉址沒有網址", bad(func(s *Site) { s.Type = TypeRedirect }), "redirectTo"},
		{"轉址代碼不對", bad(func(s *Site) { s.Type = TypeRedirect; s.RedirectTo = "https://a.localhost"; s.RedirectCode = 200 }), "redirectCode"},
		{"狀態碼不對", bad(func(s *Site) { s.Type = TypeRespond; s.Status = 42 }), "status"},
		{"規則是整個網域", bad(func(s *Site) { s.Rules = []Rule{{Path: "/", Action: s.Action}} }), "rules[0].path"},
		{"規則路徑有空白", bad(func(s *Site) { s.Rules = []Rule{{Path: "/a b", Action: s.Action}} }), "rules[0].path"},
		{"規則重複", bad(func(s *Site) {
			s.Rules = []Rule{{Path: "/api", Action: s.Action}, {Path: "/api/*", Action: s.Action}}
		}), "rules[1].path"},
		{"規則沒有目標", bad(func(s *Site) { s.Rules = []Rule{{Path: "/api", Action: NewAction()}} }), "rules[0].targets"},
		{"逾時格式不對", bad(func(s *Site) { s.Options.DialTimeout = "5 sec" }), "options.dialTimeout"},
		{"大小格式錯誤", bad(func(s *Site) { s.Options.MaxBody = "很大" }), "options.maxBody"},
		{"標頭名稱有空白", bad(func(s *Site) { s.Options.RequestHeaders = []HeaderRule{{Op: "set", Name: "X A", Value: "1"}} }), "options.requestHeaders[0].name"},
		{"標頭內容換行", bad(func(s *Site) { s.Options.ResponseHeaders = []HeaderRule{{Op: "set", Name: "X-A", Value: "1\n2"}} }), "options.responseHeaders[0].value"},
		{"自訂 Host 沒填", bad(func(s *Site) { s.Options.HostHeader = HostCustom }), "options.hostHeaderValue"},
		{"有帳號沒密碼", bad(func(s *Site) { s.Options.Username = "dev" }), "options.password"},
		{"CORS 來源不是網址", bad(func(s *Site) { s.Options.CORS = true; s.Options.CORSOrigins = []string{"shop"} }), "options.corsOrigins"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ps := check(t, c.site)
			if len(ps) == 0 {
				t.Fatal("應該報錯")
			}
			if ps[0].Site != c.site.ID || ps[0].Field != c.field || ps[0].Message == "" {
				t.Errorf("得到 %+v；要的是欄位 %s", ps[0], c.field)
			}
		})
	}
}

func TestValidateFindsDuplicateDomains(t *testing.T) {
	ps := check(t, site("shop.localhost", "5173"), site("SHOP", "5174"))
	if len(ps) != 1 || ps[0].Site != "id-SHOP" || ps[0].Field != "domains" || !strings.Contains(ps[0].Message, "shop.localhost") {
		t.Errorf("得到 %+v", ps)
	}
}

func TestValidateIgnoresFieldsOfOtherTypes(t *testing.T) {
	s := site("shop.localhost", "這個不是目標")
	s.Type = TypeRespond
	s.Body = "ok"
	if ps := check(t, s); len(ps) != 0 {
		t.Errorf("固定回應不該檢查目標：%v", ps)
	}
}

func TestValidateSettings(t *testing.T) {
	cases := map[string]func(*Settings){
		"settings.protocols":        func(s *Settings) { s.Protocols = nil },
		"settings.idleTimeout":      func(s *Settings) { s.IdleTimeout = "久一點" },
		"settings.logLevel":         func(s *Settings) { s.LogLevel = "LOUD" },
		"settings.logMaxSize":       func(s *Settings) { s.LogMaxSize = "0" },
		"settings.logKeep":          func(s *Settings) { s.LogKeep = -1 },
		"settings.historyKeep":      func(s *Settings) { s.HistoryKeep = MostKept + 1 },
		"settings.statsDays":        func(s *Settings) { s.StatsDays = 366 },
		"settings.statsPaths":       func(s *Settings) { s.StatsPaths = 9 },
		"settings.eventMaxSize":     func(s *Settings) { s.EventMaxSize = "9KB" },
		"settings.eventKeep":        func(s *Settings) { s.EventKeep = -1 },
		"settings.updateCheckHours": func(s *Settings) { s.UpdateCheckHours = -1 },
		"settings.certLifetime":     func(s *Settings) { s.CertLifetime = "30d" },
		"settings.caName":           func(s *Settings) { s.CAName = "" },
		"settings.hostAddress":      func(s *Settings) { s.HostAddress = "a b" },
	}
	for field, edit := range cases {
		c := Default()
		edit(&c.Settings)
		Normalize(&c)
		ps := Validate(c, Ports{HTTP: 80, HTTPS: 443, UI: 8900})
		if len(ps) != 1 || ps[0].Field != field || ps[0].Site != "" {
			t.Errorf("%s：得到 %+v", field, ps)
		}
	}
	for name, edit := range map[string]func(*Settings){
		"預設值": func(*Settings) {},
		"不限制": func(s *Settings) {
			s.LogKeep, s.HistoryKeep, s.EventKeep, s.BenchKeep, s.MailKeep = 0, 0, 0, 0, 0
			s.InspectFor, s.InspectHold, s.InspectDisk, s.BenchTime, s.DiskWarn = "", "", "", "", "0"
		},
		"超過原本的上限": func(s *Settings) {
			s.LogKeep, s.HistoryKeep, s.EventKeep, s.BenchKeep, s.MailKeep, s.StatsDays = 101, 1001, 101, 101, 5001, 91
			s.InspectFor, s.BenchTime = "8d", "45m"
		},
	} {
		c := Default()
		edit(&c.Settings)
		Normalize(&c)
		if ps := Validate(c, Ports{HTTP: 80, HTTPS: 443, UI: 8900}); len(ps) != 0 {
			t.Errorf("%s應該沒有問題：%v", name, ps)
		}
	}
}

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{"5MB": 5_000_000, "500 kb": 500_000, "1.5MiB": 1_572_864, "10": 10, "": -1, "很大": -1, "5TB": -1} {
		got, err := ParseSize(in)
		if (err != nil) != (want < 0) || (err == nil && got != want) {
			t.Errorf("%q 得到 %d %v，要的是 %d", in, got, err, want)
		}
	}
}

// 有好幾個目標時，沒有特別選的話要知道會打開哪一個。以前存的是隨機，更新之後不能自己變。
func TestBalance(t *testing.T) {
	if got := NewSite().Options.Balance; got != "first" {
		t.Errorf("新的網域要照順序，得到 %q", got)
	}
	var old Site
	if err := json.Unmarshal([]byte(`{"targets":["localhost:1","localhost:2"],"options":{"balance":"random"}}`), &old); err != nil || old.Options.Balance != "random" {
		t.Errorf("存過的不能變，得到 %q %v", old.Options.Balance, err)
	}
}

// 只有一個目標時沒有在分，存著的是舊的預設。之後加第二個目標，要用新的預設。
func TestBalanceUnused(t *testing.T) {
	for text, want := range map[string]string{
		`{"targets":["localhost:1"],"options":{"balance":"random"}}`:                                                                   "first",
		`{"targets":["localhost:1"],"rules":[{"path":"/api","targets":["localhost:2","localhost:3"]}],"options":{"balance":"random"}}`: "random",
		`{"type":"respond","targets":["localhost:1","localhost:2"],"options":{"balance":"cookie"}}`:                                    "cookie", // 類型切回來時，填過的要還在
	} {
		var s Site
		if err := json.Unmarshal([]byte(text), &s); err != nil || s.Options.Balance != want {
			t.Errorf("%s 得到 %q %v，要的是 %q", text, s.Options.Balance, err, want)
		}
	}
}

// 資料夾可以是電腦上的完整位置，也可以是 sites 裡面的。
func TestFolder(t *testing.T) {
	for typed, want := range map[string]string{
		` "C:\work\my docs\" `: `C:\work\my docs`, "c:/work/docs/": `c:\work\docs`, `D:\`: `D:\`, "/home/me/docs/": "/home/me/docs", "/": "/",
		`docs\guide\`: "docs/guide", "docs": "docs", "": "",
	} {
		c := with(folderSite("docs.localhost", typed))
		Normalize(&c)
		if got := c.Sites[0].Folder; got != want {
			t.Errorf("%q 整理成 %q，要的是 %q", typed, got, want)
		}
		if ps := Validate(c, Ports{}); len(ps) > 0 {
			t.Errorf("%q 應該可以用：%v", typed, ps)
		}
	}
	for typed, want := range map[string]string{`\\server\share`: "這台電腦", "//server/share": "這台電腦", "C:docs": "完整路徑", "../secret": "完整路徑", "a\nb": "完整路徑"} {
		c := with(folderSite("docs.localhost", typed))
		Normalize(&c)
		if ps := Validate(c, Ports{}); len(ps) != 1 || ps[0].Field != "folder" || !strings.Contains(ps[0].Message, want) {
			t.Errorf("%q 要說「%s」，得到 %v", typed, want, ps)
		}
	}
	for folder, want := range map[string]bool{`C:\work`: true, "/home/me": true, "docs": false, "": false} {
		if got := folderSite("a", folder).OnComputer(); got != want {
			t.Errorf("%q 要不要請 devdomain-host 讀：%v", folder, got)
		}
	}
}
