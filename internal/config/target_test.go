package config

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// problemsOf 是一筆網域整理過之後有哪些欄位不對。
func problemsOf(t *testing.T, edit func(*Site)) string {
	t.Helper()
	s := NewSite()
	s.ID, s.Domains, s.Targets = "a", []string{"shop"}, []string{"5173", "5174"}
	edit(&s)
	c := Default()
	c.Sites = []Site{s}
	Normalize(&c)
	var out []string
	for _, p := range Validate(c, Ports{80, 443, 8900}) {
		out = append(out, p.Field+" "+p.Message)
	}
	return strings.Join(out, "\n")
}

func TestSharesFollowTheTargets(t *testing.T) {
	a := NewAction()
	a.Targets = []string{"5173", "localhost:5174", "api:80"}
	a.Shares = map[string]Share{"5173": {Weight: 3}, "localhost:5174": {Off: true}, "api:80": {Weight: 1}, "localhost:9999": {Weight: 5}}
	a.normalize()
	if want := map[string]Share{"localhost:5173": {3, false}, "localhost:5174": {1, true}}; !reflect.DeepEqual(a.Shares, want) {
		t.Errorf("寫法要跟清單一樣，不在清單上的和跟平常一樣的不用留，得到 %+v", a.Shares)
	}
	if got := a.Active(); !reflect.DeepEqual(got, []string{"localhost:5173", "api:80"}) {
		t.Errorf("先不用的不算，得到 %v", got)
	}
	if got := a.Weights(); !reflect.DeepEqual(got, []int{3, 1}) {
		t.Errorf("得到 %v", got)
	}
	a.Shares = nil
	if got := a.Weights(); got != nil {
		t.Errorf("都一樣時不用寫比重，得到 %v", got)
	}
}

// 只剩一個在用的目標時，跟只填一個一樣，先請 devdomain-host 連。
func TestOneActiveTargetGoesThroughTheHost(t *testing.T) {
	a := NewAction()
	a.Targets, a.Shares = []string{"localhost:5173", "localhost:5174"}, map[string]Share{"localhost:5173": {1, true}}
	if port, ok := a.Through(); !ok || port != 5174 || a.Splits() {
		t.Errorf("得到 %d %v %v", port, ok, a.Splits())
	}
}

func TestSharesAreChecked(t *testing.T) {
	for want, shares := range map[string]map[string]Share{
		"targets 至少要留一個目標":                        {"5173": {Off: true}, "5174": {Off: true}},
		"targets localhost:5174 的比重要在 1 到 100 之間": {"5174": {Weight: 101}},
		"": {"5173": {Weight: 100}, "5174": {Off: true}},
	} {
		if got := problemsOf(t, func(s *Site) { s.Shares = shares }); got != want {
			t.Errorf("要說「%s」，得到「%s」", want, got)
		}
	}
}

func TestFailureOptionsAreTidiedAndChecked(t *testing.T) {
	o := DefaultOptions()
	o.FailStatus, o.HealthStatus, o.HealthPath, o.WaitFor = "502, 503、5XX", " 2XX ", "healthz?full=1", " 10S"
	o.normalize()
	if o.FailStatus != "502 503 5xx" || o.HealthStatus != "2xx" || o.HealthPath != "/healthz?full=1" || o.WaitFor != "10s" {
		t.Errorf("得到 %+v", o)
	}
	for field, edit := range map[string]func(*Options){
		"balanceKey":    func(o *Options) { o.Balance = "header" },
		"waitFor":       func(o *Options) { o.WaitFor = "很久" },
		"retryAfter":    func(o *Options) { o.RetryAfter = "2" },
		"maxFails":      func(o *Options) { o.MaxFails = 0 },
		"failStatus":    func(o *Options) { o.FailStatus = "503 404" },
		"healthPath":    func(o *Options) { o.HealthPath = "/a b" },
		"healthEvery":   func(o *Options) { o.HealthPath, o.HealthEvery = "/", "" },
		"healthTimeout": func(o *Options) { o.HealthPath, o.HealthTimeout = "/", "0s" },
		"healthStatus":  func(o *Options) { o.HealthPath, o.HealthStatus = "/", "200 204" },
	} {
		if got := problemsOf(t, func(s *Site) { edit(&s.Options) }); !strings.HasPrefix(got, "options."+field+" ") || strings.Contains(got, "\n") {
			t.Errorf("%s 要不能存，得到「%s」", field, got)
		}
	}
	if got := problemsOf(t, func(s *Site) {
		s.Options.Balance, s.Options.BalanceKey, s.Options.WaitFor, s.Options.RetryAfter, s.Options.FailStatus = "query", "user_id", "30s", "", "429 5xx"
	}); got != "" {
		t.Errorf("要可以存，得到「%s」", got)
	}
}

func rule(edit func(*Rule)) Rule {
	r := Rule{Path: "/api", Action: NewAction()}
	r.Targets = []string{"5000"}
	edit(&r)
	return r
}

func TestRuleConditionsAreTidied(t *testing.T) {
	r := rule(func(r *Rule) {
		r.When = []Condition{{"method", "x", "", "get, post"}, {"header", " X-Version ", "is", " 2 "}, {"cookie", "beta", "exists", "1"}}
		r.StripPrefix, r.Rewrite = true, "v2/"
	})
	r.normalize()
	if want := []Condition{{"method", "", "is", "GET POST"}, {"header", "X-Version", "is", "2"}, {"cookie", "beta", "exists", ""}}; !reflect.DeepEqual(r.When, want) {
		t.Errorf("得到 %+v", r.When)
	}
	if r.Rewrite != "/v2" || r.StripPrefix {
		t.Errorf("換成別的路徑時，就不是去掉，得到 %q %v", r.Rewrite, r.StripPrefix)
	}
}

func TestSamePathNeedsDifferentConditions(t *testing.T) {
	two := []Condition{{"header", "X-Version", "is", "2"}}
	for title, x := range map[string]struct {
		rules []Rule
		want  string
	}{
		"條件不一樣":     {[]Rule{rule(func(r *Rule) { r.When = two }), rule(func(*Rule) {})}, ""},
		"只有一條是完全一樣": {[]Rule{rule(func(r *Rule) { r.Exact = true }), rule(func(*Rule) {})}, ""},
		"都沒有條件":     {[]Rule{rule(func(*Rule) {}), rule(func(*Rule) {})}, "rules[1].path 路徑 /api 重複了"},
		"條件一樣":      {[]Rule{rule(func(r *Rule) { r.When = two }), rule(func(r *Rule) { r.When = two })}, "rules[1].path 有兩條規則的路徑和條件一樣"},
		"整個網域要有條件":  {[]Rule{rule(func(r *Rule) { r.Path = "" })}, "rules[0].path 還沒填路徑，例如 /api"},
		"整個網域有條件":   {[]Rule{rule(func(r *Rule) { r.Path, r.When = "", two })}, ""},
		"只有首頁":      {[]Rule{rule(func(r *Rule) { r.Path, r.Exact = "/", true })}, ""},
	} {
		if got := problemsOf(t, func(s *Site) { s.Rules = x.rules }); got != x.want {
			t.Errorf("%s：要是「%s」，得到「%s」", title, x.want, got)
		}
	}
}

func TestConditionsAreChecked(t *testing.T) {
	for _, c := range []Condition{
		{"ip", "a", "is", "1"}, {"header", "a", "like", "1"}, {"method", "", "is", ""}, {"method", "", "is", "GET /"}, {"header", "", "is", "1"},
		{"header", "X Y", "is", "1"}, {"query", "a{b}", "is", "1"}, {"cookie", "a;b", "is", "1"}, {"query", "a", "match", "("}, {"query", "a", "match", ""}, {"query", "a", "has", ""}, {"header", "A", "is", "x\ny"},
	} {
		if got := problemsOf(t, func(s *Site) { s.Rules = []Rule{rule(func(r *Rule) { r.When = []Condition{c} })} }); !strings.HasPrefix(got, "rules[0].when ") {
			t.Errorf("%+v 要不能存，得到「%s」", c, got)
		}
	}
	for _, c := range []Condition{{"query", "filter[name]", "is", ""}, {"header", "X-A", "match", `^v\d+$`}, {"cookie", "session.id", "missing", ""}, {"method", "", "not", "GET"}} {
		if got := problemsOf(t, func(s *Site) { s.Rules = []Rule{rule(func(r *Rule) { r.When = []Condition{c} })} }); got != "" {
			t.Errorf("%+v 要可以存，得到「%s」", c, got)
		}
	}
}

// 舊的設定檔沒有這些欄位，讀進來要是平常的樣子。
func TestOldFilesGetTheDefaults(t *testing.T) {
	var s Site
	if err := json.Unmarshal([]byte(`{"id":"a","domains":["shop.localhost"],"type":"proxy","targets":["localhost:5173","localhost:5174"],"rules":[{"path":"/api","stripPrefix":true,"targets":["localhost:5000"]}],"options":{"balance":"round_robin"}}`), &s); err != nil {
		t.Fatal(err)
	}
	if s.Options.RetryAfter != "2s" || s.Options.MaxFails != 1 || s.Options.WaitFor != "" || s.Options.HealthPath != "" || s.Shares == nil || s.Rules[0].When == nil || !s.Rules[0].StripPrefix {
		t.Errorf("得到 %+v", s)
	}
}
