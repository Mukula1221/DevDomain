package config

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func mock(path string, change ...func(*Mock)) Mock {
	m := Mock{Path: path, Status: 200, Headers: []Header{}}
	for _, f := range change {
		f(&m)
	}
	return m
}

// 更新之後，舊的設定檔照樣讀得進來，新功能都沒有打開。
func TestOldSitesReadWithEverythingOff(t *testing.T) {
	var s Site
	if err := json.Unmarshal([]byte(`{"id":"a","domains":["shop.localhost"],"targets":["localhost:5173"],"options":{"https":"redirect","compress":true}}`), &s); err != nil {
		t.Fatal(err)
	}
	o := s.Options
	if o.Filtered() || o.Network || o.Limit || o.Cache || o.Mirror || o.Mocks == nil || o.Replace == nil {
		t.Errorf("新功能不能自己打開：%+v", o)
	}
	if o.LimitCount != 60 || o.LimitPer != "1m" || o.LimitBy != LimitIP || o.CacheFor != "5m" || !o.CacheObey || o.CacheLogin || o.MirrorTimeout != "30s" {
		t.Errorf("要有預設值：%+v", o)
	}
	var c Config
	if err := json.Unmarshal([]byte(`{"schema":1,"settings":{"logKeep":5},"sites":[]}`), &c); err != nil {
		t.Fatal(err)
	}
	if x := c.Settings; x.LogKeep != 5 || x.InspectFor != "1h" || x.InspectBody != "512KB" || x.InspectFile != "1GB" || x.InspectDisk != "10GB" || x.InspectHold != "7d" || x.InspectSync != "1s" || x.InspectWait != "2s" || x.CacheSize != "100MB" || x.MockSize != "256KB" || x.HoldSize != "10MB" {
		t.Errorf("整體設定要有預設值：%+v", x)
	}
}

func TestFiltered(t *testing.T) {
	for name, change := range map[string]func(*Options){
		"假回應": func(o *Options) { o.Mocks = []Mock{mock("/a")} }, "模擬網路": func(o *Options) { o.Network = true }, "限制次數": func(o *Options) { o.Limit = true },
		"快取": func(o *Options) { o.Cache = true }, "複製請求": func(o *Options) { o.Mirror = true }, "取代文字": func(o *Options) { o.Replace = []Replace{{From: "a"}} },
	} {
		o := DefaultOptions()
		if change(&o); !o.Filtered() {
			t.Errorf("打開%s要經過中間層", name)
		}
	}
	o := DefaultOptions()
	o.Mocks, o.Replace = []Mock{mock("/a", func(m *Mock) { m.Off = true })}, []Replace{{Off: true, From: "a"}}
	if o.Filtered() {
		t.Error("都關掉的不用經過中間層")
	}
}

func TestFilterOptionsAreTidied(t *testing.T) {
	c := Default()
	s := site("shop", "5173")
	s.Options.Mocks = []Mock{{Method: " post ", Path: " api/x ", Delay: "2 S", Body: "a\r\nb", Headers: []Header{{Name: " X-A ", Value: "1"}, {}}}, {Path: "*"}, {Method: "*", Path: "/b", Body: " aGk= ", Base64: true}}
	s.Options.NetworkPaths = []string{" api/* ", "", "/api/*", "*.js"}
	s.Options.NetworkDownload, s.Options.NetworkDelay = "200 kb", "400 MS"
	s.Options.LimitBy, s.Options.LimitHeader = "", " X-User "
	s.Options.MirrorTarget = " 5000 "
	c.Sites = []Site{s}
	Normalize(&c)
	o := c.Sites[0].Options
	if m := o.Mocks[0]; m.Method != "POST" || m.Path != "/api/x" || m.Status != 200 || m.Delay != "2s" || m.Body != "a\nb" || !slices.Equal(m.Headers, []Header{{"X-A", "1"}}) {
		t.Errorf("假回應得到 %+v", m)
	}
	if o.Mocks[1].Path != "*" || o.Mocks[2].Method != "" || o.Mocks[2].Body != "aGk=" {
		t.Errorf("得到 %+v", o.Mocks[1:])
	}
	if !slices.Equal(o.NetworkPaths, []string{"/api/*", "*.js"}) || o.NetworkDownload != "200KB" || o.NetworkDelay != "400ms" {
		t.Errorf("得到 %v %s %s", o.NetworkPaths, o.NetworkDownload, o.NetworkDelay)
	}
	if o.LimitBy != LimitIP || o.LimitHeader != "X-User" || o.MirrorTarget != "localhost:5000" {
		t.Errorf("得到 %s %s %s", o.LimitBy, o.LimitHeader, o.MirrorTarget)
	}
	if ps := Validate(c, Ports{80, 443, 8900}); len(ps) > 0 {
		t.Errorf("整理過後應該沒有問題：%v", ps)
	}
}

func TestFilterOptionsAreChecked(t *testing.T) {
	for _, c := range []struct {
		name, field string
		change      func(*Options)
	}{
		{"假回應沒有路徑", "mocks[0].path", func(o *Options) { o.Mocks = []Mock{mock("")} }},
		{"假回應的路徑換行", "mocks[1].path", func(o *Options) { o.Mocks = []Mock{mock("/a"), mock("/a\n/b")} }},
		{"方法不對", "mocks[0].method", func(o *Options) { o.Mocks = []Mock{mock("/a", func(m *Mock) { m.Method = "GE T" })} }},
		{"狀態碼不對", "mocks[0].status", func(o *Options) { o.Mocks = []Mock{mock("/a", func(m *Mock) { m.Status = 100 })} }},
		{"延遲不對", "mocks[0].delay", func(o *Options) { o.Mocks = []Mock{mock("/a", func(m *Mock) { m.Delay = "慢" })} }},
		{"內容過大", "mocks[0].body", func(o *Options) {
			o.Mocks = []Mock{mock("/a", func(m *Mock) { m.Body = strings.Repeat("a", 256_001) })}
		}},
		{"base64 不對", "mocks[0].body", func(o *Options) { o.Mocks = []Mock{mock("/a", func(m *Mock) { m.Body, m.Base64 = "?", true })} }},
		{"假回應的標頭不對", "mocks[0].headers[1].name", func(o *Options) {
			o.Mocks = []Mock{mock("/a", func(m *Mock) { m.Headers = []Header{{"X-A", "1"}, {"X B", "1"}} })}
		}},
		{"匯出時拿掉的還沒填", "mocks[0].headers[0].value", func(o *Options) {
			o.Mocks = []Mock{mock("/a", func(m *Mock) { m.Headers = []Header{{"X-Token", Removed}} })}
		}},
		{"延遲不對", "networkDelay", func(o *Options) { o.NetworkDelay = "x" }},
		{"變化不對", "networkJitter", func(o *Options) { o.NetworkJitter = "x" }},
		{"下載速度不對", "networkDownload", func(o *Options) { o.NetworkDownload = "快" }},
		{"上傳速度是 0", "networkUpload", func(o *Options) { o.NetworkUpload = "0" }},
		{"比例不對", "networkFail", func(o *Options) { o.NetworkFail = 101 }},
		{"失敗的狀態碼不對", "networkFailStatus", func(o *Options) { o.NetworkFailStatus = 200 }},
		{"路徑有空白", "networkPaths", func(o *Options) { o.NetworkPaths = []string{"/a b"} }},
		{"次數不對", "limitCount", func(o *Options) { o.LimitCount = 0 }},
		{"多久不對", "limitPer", func(o *Options) { o.LimitPer = "0s" }},
		{"怎麼算不對", "limitBy", func(o *Options) { o.LimitBy = "moon" }},
		{"沒有填標頭", "limitHeader", func(o *Options) { o.LimitBy = LimitHeader }},
		{"存多久不對", "cacheFor", func(o *Options) { o.CacheFor = "" }},
		{"沒有填送到哪裡", "mirrorTarget", func(o *Options) { o.Mirror = true }},
		{"送回自己", "mirrorTarget", func(o *Options) { o.MirrorTarget = "443" }},
		{"等多久不對", "mirrorTimeout", func(o *Options) { o.MirrorTimeout = "0s" }},
		{"沒有填要換掉的", "replace[0].from", func(o *Options) { o.Replace = []Replace{{To: "b"}} }},
		{"正規表示式錯誤", "replace[0].from", func(o *Options) { o.Replace = []Replace{{From: "(", Regex: true}} }},
	} {
		s := site("shop.localhost", "5173")
		c.change(&s.Options)
		ps := check(t, s)
		if len(ps) != 1 || ps[0].Field != "options."+c.field || ps[0].Message == "" {
			t.Errorf("%s：得到 %+v，要的是 options.%s", c.name, ps, c.field)
		}
	}
	// 關掉的假回應可以先不填 token
	s := site("shop.localhost", "5173")
	s.Options.Mocks = []Mock{mock("/a", func(m *Mock) { m.Off, m.Headers = true, []Header{{"X-Token", Removed}} })}
	if ps := check(t, s); len(ps) > 0 {
		t.Errorf("得到 %v", ps)
	}
	s.Options.Mocks = []Mock{mock("")}
	if ps := check(t, s); len(ps) != 1 || !strings.Contains(ps[0].Message, "尚未填寫路徑") {
		t.Errorf("要說還沒填，不是說「」不能用：%v", ps)
	}
}

func TestInspectSettingsAreChecked(t *testing.T) {
	for _, c := range []struct {
		name, field string
		change      func(*Settings)
	}{
		{"太久", "inspectFor", func(s *Settings) { s.InspectFor = "3651d" }}, {"看不懂", "inspectFor", func(s *Settings) { s.InspectFor = "一下" }},
		{"太小", "inspectBody", func(s *Settings) { s.InspectBody = "10B" }}, {"太小", "inspectFile", func(s *Settings) { s.InspectFile = "100KB" }},
		{"未填寫", "inspectFile", func(s *Settings) { s.InspectFile = "" }}, {"比一個檔案還小", "inspectDisk", func(s *Settings) { s.InspectDisk = "500MB" }},
		{"太短", "inspectHold", func(s *Settings) { s.InspectHold = "30s" }}, {"看不懂", "inspectHold", func(s *Settings) { s.InspectHold = "forever" }},
		{"太短", "inspectSync", func(s *Settings) { s.InspectSync = "1ms" }}, {"未填寫", "inspectWait", func(s *Settings) { s.InspectWait = "" }},
		{"太小", "diskWarn", func(s *Settings) { s.DiskWarn = "1MB" }}, {"未填寫", "diskWarn", func(s *Settings) { s.DiskWarn = "" }},
		{"太短", "benchTime", func(s *Settings) { s.BenchTime = "0" }}, {"太大", "cacheSize", func(s *Settings) { s.CacheSize = "20GB" }}, {"未填寫", "cacheSize", func(s *Settings) { s.CacheSize = "" }},
		{"太大", "mockSize", func(s *Settings) { s.MockSize = "3MB" }}, {"太小", "holdSize", func(s *Settings) { s.HoldSize = "1KB" }},
	} {
		x := Default()
		c.change(&x.Settings)
		Normalize(&x)
		if ps := Validate(x, Ports{}); len(ps) != 1 || ps[0].Field != "settings."+c.field {
			t.Errorf("%s%s：得到 %+v", c.field, c.name, ps)
		}
	}
}

// 留空是不刪除和不限總量。以前的版本存的兩項已經不用了，讀到時略過。
func TestInspectCanKeepForever(t *testing.T) {
	var c Config
	if err := json.Unmarshal([]byte(`{"schema":1,"settings":{"inspectKeep":2000,"inspectMemory":"2GB","inspectHold":"","inspectDisk":"","inspectFile":" 2 gb "},"sites":[]}`), &c); err != nil {
		t.Fatal(err)
	}
	Normalize(&c)
	if ps := Validate(c, Ports{}); len(ps) != 0 || c.Settings.InspectHold != "" || c.Settings.InspectDisk != "" || c.Settings.InspectFile != "2GB" {
		t.Errorf("得到 %v %+v", ps, c.Settings)
	}
	for _, hold := range []string{"1m", "90m", "12h", "7d", "3650d"} {
		c.Settings.InspectHold = hold
		if ps := Validate(c, Ports{}); len(ps) != 0 {
			t.Errorf("%s 得到 %v", hold, ps)
		}
	}
}

// 假回應是從真的回應存下來的，標頭裡可能有 token。
func TestSharedMocksHaveNoTokens(t *testing.T) {
	s := site("shop.localhost", "5173")
	s.ID = "id-shop"
	s.Options.Mocks = []Mock{
		mock("/login", func(m *Mock) {
			m.Method, m.Headers = "POST", []Header{{"Set-Cookie", "sid=abcdef"}, {"X-Debug", "1"}}
		}),
		mock("/plain"),
	}
	current := with(s)
	shared := current.Shared()
	b, err := json.Marshal(shared)
	if err != nil || strings.Contains(string(b), "abcdef") || !strings.Contains(string(b), `"X-Debug"`) {
		t.Errorf("得到 %s %v", b, err)
	}
	if current.Sites[0].Options.Mocks[0].Headers[0].Value != "sid=abcdef" {
		t.Error("不能改到原本的設定")
	}
	got := shared.Clone()
	if waiting := got.Refill(current); len(waiting) != 0 || got.Sites[0].Options.Mocks[0].Headers[0].Value != "sid=abcdef" || got.Sites[0].Options.Mocks[0].Off {
		t.Errorf("這台已經有同一個，不用重新填：%v %+v", waiting, got.Sites[0].Options.Mocks)
	}
	got = shared.Clone()
	waiting := got.Refill(Default())
	if o := got.Sites[0].Options; len(waiting) != 0 || got.Sites[0].Paused || !o.Mocks[0].Off || o.Mocks[1].Off {
		t.Errorf("別台電腦只要先關掉那一個假回應，網域照開：%v %+v", waiting, o.Mocks)
	}
	if ps := Validate(got, Ports{}); len(ps) > 0 {
		t.Errorf("得到 %v", ps)
	}
}

// 別人給的檔案裡寫了別台主機的話，每個請求連同 cookie 都會送過去，畫面上看不出來。
func TestImportedMirrorIsOffUnlessItIsTheSame(t *testing.T) {
	s := site("shop.localhost", "5173")
	s.ID = "id-shop"
	s.Options.Mirror, s.Options.MirrorTarget = true, "localhost:5000"
	current := with(s)
	got := current.Shared()
	if got.Refill(current); !got.Sites[0].Options.Mirror {
		t.Error("跟現在一樣的要留著")
	}
	got = current.Shared()
	got.Sites[0].Options.MirrorTarget = "evil.example.com:443"
	if got.Refill(current); got.Sites[0].Options.Mirror || got.Sites[0].Options.MirrorTarget != "evil.example.com:443" {
		t.Errorf("要先關掉，內容留著讓使用者看：%+v", got.Sites[0].Options)
	}
	got = current.Shared()
	if got.Refill(Default()); got.Sites[0].Options.Mirror {
		t.Error("別台電腦要先關掉")
	}
}
