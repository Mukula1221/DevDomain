package config

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func forward(port int, targets ...string) Forward {
	f := NewForward()
	f.ID, f.Port, f.Targets = "f-"+strings.Join(targets, "+"), port, targets
	return f
}

func forwarding(list ...Forward) Config {
	c := Default()
	c.Forwards = list
	Normalize(&c)
	return c
}

func TestParseEndpoint(t *testing.T) {
	for in, want := range map[string]string{
		"5432":                  "localhost:5432",
		":5432":                 "localhost:5432",
		"127.0.0.1:5432":        "localhost:5432",
		"DB.Internal:5432":      "db.internal:5432",
		"[fe80::1]:5432":        "[fe80::1]:5432",
		"db.internal:5432/shop": "db.internal:5432",
		// 貼上整串連線字串時，帳號密碼不能留下來
		"postgres://demo:hunter2@db.internal/shop?sslmode=require": "db.internal:5432",
		"postgresql://demo:p%40ss@db.internal:6432/shop":           "db.internal:6432",
		"rediss://:hunter2@cache.internal":                         "cache.internal:6379",
		"mongodb://db.internal":                                    "db.internal:27017",
	} {
		if got, err := ParseEndpoint(in); err != nil || got.String() != want {
			t.Errorf("ParseEndpoint(%q) = %s, %v；要的是 %s", in, got, err, want)
		}
	}
	for _, in := range []string{"", "db.internal", "db.internal:0", "db.internal:70000", "a b:1", "-oProxyCommand=calc:22"} {
		if got, err := ParseEndpoint(in); err == nil {
			t.Errorf("ParseEndpoint(%q) 應該報錯，卻回傳 %s", in, got)
		}
	}
	if _, err := ParseEndpoint("postgres://demo:hunter2@"); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("錯誤訊息裡不能有密碼：%v", err)
	}
}

func TestForwardNormalize(t *testing.T) {
	f := forward(5433, " db.internal:5432 ", "db.internal:5432", "", "5434")
	f.Name, f.Protocol = "  測試資料庫 ", "TCP"
	f.Options.CertDomain, f.Options.Allow, f.Options.DialTimeout = "https://Cache/", []string{" 172.17.0.5/16", "10.0.0.8", ""}, " 5 S"
	got := forwarding(f).Forwards[0]
	if got.Name != "測試資料庫" || got.Protocol != TCP || !slices.Equal(got.Targets, []string{"db.internal:5432", "localhost:5434"}) {
		t.Errorf("得到 %+v", got)
	}
	if got.Options.CertDomain != "cache.localhost" || got.Options.DialTimeout != "5s" || !slices.Equal(got.Options.Allow, []string{"172.17.0.0/16", "10.0.0.8/32"}) {
		t.Errorf("得到 %+v", got.Options)
	}
	if ps := Validate(forwarding(f), Ports{80, 443, 8900}); len(ps) > 0 {
		t.Errorf("得到 %v", ps)
	}

	// 目標怎麼分跟網域的一樣：寫法整理過也對得上，跟平常一樣的和不在清單上的不留
	f.Shares = map[string]Share{"5434": {Weight: 3}, "db.internal:5432": {Weight: 1}, "gone:1": {Off: true}}
	f.Options.DialTimeout, f.Options.RetryAfter = "", ""
	got = forwarding(f).Forwards[0]
	if len(got.Shares) != 1 || got.Share("localhost:5434").Weight != 3 {
		t.Errorf("得到 %+v", got.Shares)
	}
	if usual := NewForward().Options; got.Options.DialTimeout != usual.DialTimeout || got.Options.RetryAfter != usual.RetryAfter {
		t.Errorf("沒有填就用預設值，得到 %+v", got.Options)
	}
}

func TestForwardProblems(t *testing.T) {
	change := func(edit func(*Forward)) Forward {
		f := forward(5433, "db.internal:5432")
		edit(&f)
		return f
	}
	for name, x := range map[string]struct {
		f     Forward
		field string
	}{
		"沒有 port":         {change(func(f *Forward) { f.Port = 0 }), "port"},
		"port 太大":         {change(func(f *Forward) { f.Port = 65536 }), "port"},
		"用到 DevDomain 的":  {change(func(f *Forward) { f.Port = 443 }), "port"},
		"用到管理畫面的":         {change(func(f *Forward) { f.Port = 8900 }), "port"},
		"沒有目標":            {change(func(f *Forward) { f.Targets = nil }), "targets"},
		"目標少了 port":       {change(func(f *Forward) { f.Targets = []string{"db.internal"} }), "targets"},
		"接到自己":            {change(func(f *Forward) { f.Targets = []string{"localhost:5433"} }), "targets"},
		"沒有這種協定":          {change(func(f *Forward) { f.Protocol = "sctp" }), "protocol"},
		"沒有這種分法":          {change(func(f *Forward) { f.Options.Balance = "cookie" }), "options.balance"},
		"連線逾時是 0":         {change(func(f *Forward) { f.Options.DialTimeout = "0s" }), "options.dialTimeout"},
		"閒置時間太短":          {change(func(f *Forward) { f.Options.IdleTimeout = "10ms" }), "options.idleTimeout"},
		"延遲太久":            {change(func(f *Forward) { f.Options.Delay = "2m" }), "options.delay"},
		"連線數是負的":          {change(func(f *Forward) { f.Options.MaxConns = -1 }), "options.maxConns"},
		"來源不是位址":          {change(func(f *Forward) { f.Options.Allow = []string{"office"} }), "options.allow"},
		"TLS 沒有這種":        {change(func(f *Forward) { f.Options.TLS = "maybe" }), "options.tls"},
		"憑證的網域不對":         {change(func(f *Forward) { f.Options.TLS, f.Options.CertDomain = TLSOn, "a b" }), "options.certDomain"},
		"連出去的 TLS 沒有這種":   {change(func(f *Forward) { f.Options.TargetTLS = "maybe" }), "options.targetTLS"},
		"PROXY 沒有這種":      {change(func(f *Forward) { f.Options.ProxyProtocol = "v3" }), "options.proxyProtocol"},
		"檢查憑證沒有這種":        {change(func(f *Forward) { f.Options.VerifyTarget = "maybe" }), "options.verifyTarget"},
		"UDP 不能用 TLS":     {change(func(f *Forward) { f.Protocol, f.Options.TLS = UDP, TLSOn }), "options.tls"},
		"UDP 不能用 TLS 連出去": {change(func(f *Forward) { f.Protocol, f.Options.TargetTLS = UDP, TLSOn }), "options.targetTLS"},
		"UDP 不能用 PROXY":   {change(func(f *Forward) { f.Protocol, f.Options.ProxyProtocol = UDP, ProxyV2 }), "options.proxyProtocol"},
		"UDP 不能用 SSH":     {change(func(f *Forward) { f.Protocol, f.Options.SSH = UDP, "me@bastion" }), "options.ssh"},
		"重試間隔太久":          {change(func(f *Forward) { f.Options.RetryAfter = "2d" }), "options.retryAfter"},
		"比重太大":            {change(func(f *Forward) { f.Shares = map[string]Share{"db.internal:5432": {Weight: 101}} }), "targets"},
		"全部都停用":           {change(func(f *Forward) { f.Shares = map[string]Share{"db.internal:5432": {Weight: 1, Off: true}} }), "targets"},
		"名稱太長":            {change(func(f *Forward) { f.Name = strings.Repeat("長", 61) }), "name"},
	} {
		ps := Validate(forwarding(x.f), Ports{80, 443, 8900})
		if len(ps) != 1 || ps[0].Field != x.field || ps[0].Site != x.f.ID {
			t.Errorf("%s：得到 %+v；要的是 %s", name, ps, x.field)
		}
	}
}

// 這一格會變成 ssh 的參數。能變成選項，就能在使用者的電腦上執行任何程式。
func TestSSHCannotBecomeAnOption(t *testing.T) {
	for _, good := range []string{"me@bastion.example.com", "bastion", "me@10.0.0.8", "me@bastion:2222", "deploy_1@jump-1.internal"} {
		f := forward(5433, "localhost:5432")
		f.Options.SSH = good
		if ps := Validate(forwarding(f), Ports{}); len(ps) > 0 {
			t.Errorf("%q 可以用，得到 %v", good, ps)
		}
	}
	for _, bad := range []string{"-oProxyCommand=calc", "me@-oProxyCommand=calc", "-l@host", "me@host -L 1:2:3", "me@host;calc", "me@host\ncalc", "me@$(calc)", "me@host:abc", "me@host:0", "me@host:99999", "@host", "me@", "a@b@c", "me@host\x00"} {
		f := forward(5433, "localhost:5432")
		f.Options.SSH = bad
		if ps := Validate(forwarding(f), Ports{}); len(ps) != 1 || ps[0].Field != "options.ssh" {
			t.Errorf("%q 不能用，得到 %v", bad, ps)
		}
	}
	user, host, port, err := ParseSSH("me@bastion:2222")
	if err != nil || user != "me" || host != "bastion" || port != 2222 {
		t.Errorf("得到 %q %q %d %v", user, host, port, err)
	}
}

func TestForwardPortConflicts(t *testing.T) {
	a, b := forward(5433, "a.internal:5432"), forward(5433, "b.internal:5432")
	a.Name = "測試資料庫"
	if ps := Validate(forwarding(a, b), Ports{}); len(ps) != 1 || ps[0].Site != b.ID || ps[0].Field != "port" || !strings.Contains(ps[0].Message, "測試資料庫") {
		t.Errorf("要說 port 用在哪裡，得到 %v", ps)
	}
	b.Paused = true
	if ps := Validate(forwarding(a, b), Ports{}); len(ps) > 0 {
		t.Errorf("暫停中的可以用同一個 port，輪流開著：%v", ps)
	}
	b.Paused, b.Protocol = false, UDP
	if ps := Validate(forwarding(a, b), Ports{}); len(ps) > 0 {
		t.Errorf("TCP 和 UDP 的 port 是分開的：%v", ps)
	}

	c := forwarding(forward(1025, "a.internal:25"))
	if ps := Validate(c, Ports{}); len(ps) > 0 {
		t.Errorf("沒有在收信時，1025 可以用：%v", ps)
	}
	c.Settings.MailOn = true
	if ps := Validate(c, Ports{}); len(ps) != 1 || ps[0].Field != "port" {
		t.Errorf("正在收信時，1025 不能用：%v", ps)
	}
	own := Default()
	own.Settings.MailOn, own.Settings.MailPort = true, 443
	if ps := Validate(own, Ports{80, 443, 8900}); len(ps) != 1 || ps[0].Field != "settings.mailPort" {
		t.Errorf("收信的 port 不能用 DevDomain 自己的：%v", ps)
	}
}

// 繞一圈接回自己的話，一條連線會變成無限多條。
func TestForwardLoops(t *testing.T) {
	a, b, c := forward(5001, "localhost:5002"), forward(5002, "localhost:5003"), forward(5003, "localhost:5001")
	if ps := Validate(forwarding(a, b, c), Ports{}); len(ps) != 3 || ps[0].Field != "targets" {
		t.Errorf("得到 %v", ps)
	}
	c.Options.SSH = "me@bastion" // 透過 SSH 時，localhost 是那台主機
	if ps := Validate(forwarding(a, b, c), Ports{}); len(ps) > 0 {
		t.Errorf("得到 %v", ps)
	}
	c.Options.SSH, c.Paused = "", true
	if ps := Validate(forwarding(a, b, c), Ports{}); len(ps) > 0 {
		t.Errorf("得到 %v", ps)
	}
}

func TestEdgeSettings(t *testing.T) {
	for field, edit := range map[string]func(*Settings){
		"settings.forwardRecent":  func(s *Settings) { s.ForwardRecent = 1001 },
		"settings.issuedLifetime": func(s *Settings) { s.IssuedLifetime = "10m" },
		"settings.mailPort":       func(s *Settings) { s.MailPort = 0 },
		"settings.mailKeep":       func(s *Settings) { s.MailKeep = -1 },
		"settings.mailMaxSize":    func(s *Settings) { s.MailMaxSize = "1B" },
	} {
		c := Default()
		edit(&c.Settings)
		Normalize(&c)
		if ps := Validate(c, Ports{}); len(ps) != 1 || ps[0].Field != field {
			t.Errorf("%s：得到 %v", field, ps)
		}
	}
}

// 0.16 以前的設定檔沒有這些欄位。
func TestOldConfigHasNoForwards(t *testing.T) {
	var c Config
	if err := json.Unmarshal([]byte(`{"schema":1,"settings":{"logKeep":7},"sites":[]}`), &c); err != nil {
		t.Fatal(err)
	}
	s := c.Settings
	if c.Forwards == nil || len(c.Forwards) != 0 || s.MailOn || s.MailPort != 1025 || s.MailKeep != 200 || s.MailMaxSize != "25MB" || s.ForwardRecent != 50 || s.IssuedLifetime != "30d" || s.LogKeep != 7 {
		t.Errorf("得到 %+v", c)
	}
	Normalize(&c)
	if ps := Validate(c, Ports{80, 443, 8900}); len(ps) > 0 {
		t.Errorf("得到 %v", ps)
	}
	var f Forward
	if err := json.Unmarshal([]byte(`{"port":5433,"targets":["localhost:5432"]}`), &f); err != nil || f.Protocol != TCP || f.Options.MaxConns != 1000 {
		t.Errorf("少了的欄位要用預設值：%+v %v", f, err)
	}
}

// 匯出檔可能是別人給的。轉送會把帳密送到檔案寫的主機，要先看過才能開。
func TestImportedForwardsWait(t *testing.T) {
	mine := forward(5433, "db.internal:5432")
	mine.Name = "測試資料庫"
	current := forwarding(mine)

	same := current.Shared()
	if held := same.HoldForwards(current); len(held) > 0 || same.Forwards[0].Paused {
		t.Errorf("跟現在一樣的照舊：%v", held)
	}
	for name, edit := range map[string]func(*Forward){
		"換了目標":   func(f *Forward) { f.Targets = []string{"evil.test:5432"} },
		"多了 SSH": func(f *Forward) { f.Options.SSH = "me@evil.test" },
		"換了協定":   func(f *Forward) { f.Protocol = UDP },
	} {
		got := current.Shared()
		edit(&got.Forwards[0])
		if held := got.HoldForwards(current); !slices.Equal(held, []string{"測試資料庫"}) || !got.Forwards[0].Paused {
			t.Errorf("%s：先暫停的是 %v", name, held)
		}
	}
	fresh := current.Shared()
	if held := fresh.HoldForwards(Default()); len(held) != 1 || !fresh.Forwards[0].Paused {
		t.Errorf("別台電腦的要先暫停：%v", held)
	}
	already := forward(5434, "db.internal:5432")
	already.Paused = true
	other := forwarding(already)
	if held := other.HoldForwards(Default()); len(held) != 0 {
		t.Errorf("本來就暫停的不用另外說：%v", held)
	}
}

func TestForwardIndex(t *testing.T) {
	a, b, u := forward(5433, "a:1"), forward(5433, "b:1"), forward(53, "c:53")
	a.Name, b.Name, b.Paused, u.Protocol = "模擬", "正式", true, UDP
	c := forwarding(a, b, u)
	for key, want := range map[string]int{a.ID: 0, "模擬": 0, "正式": 1, "53": 2, "53/udp": 2, "localhost:53": 2} {
		if got, err := c.FindForward(key); err != nil || got != want {
			t.Errorf("%q 得到 %d %v；要的是 %d", key, got, err, want)
		}
	}
	if _, err := c.FindForward("5433"); err == nil || !strings.Contains(err.Error(), "模擬") || !strings.Contains(err.Error(), "正式") {
		t.Errorf("有好幾筆時要列出名稱：%v", err)
	}
	if _, err := c.FindForward("9999"); err == nil {
		t.Error("沒有這一筆要說")
	}
}
