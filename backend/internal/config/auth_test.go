package config

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestAuthOptions(t *testing.T) {
	site := func(edit func(*Options)) Config {
		c := Default()
		s := NewSite()
		s.ID, s.Domains, s.Type, s.Body = "a", []string{"shop"}, TypeRespond, "x"
		edit(&s.Options)
		c.Sites = []Site{s}
		Normalize(&c)
		return c
	}
	for field, bad := range map[string][]func(*Options){
		"authURL": {
			func(o *Options) { o.AuthURL = "localhost:9091" }, func(o *Options) { o.AuthURL = "http://" }, func(o *Options) { o.AuthURL = "ftp://localhost:9091/" }, func(o *Options) { o.AuthURL = "http://me:pw@localhost:9091/" },
			func(o *Options) { o.AuthURL = "http://localhost:9091/{env.DEVDOMAIN_HOST_TOKEN}" }, func(o *Options) { o.AuthURL = "http://localhost:9091/a b" }, func(o *Options) { o.AuthURL = "http://localhost:9091/\n}" }, func(o *Options) { o.AuthURL = "https://localhost:443/auth" },
		},
		"authHeaders": {func(o *Options) { o.AuthHeaders = []string{"Remote User:"} }, func(o *Options) { o.AuthHeaders = []string{"X-User>"} }, func(o *Options) { o.AuthHeaders = []string{"X-User>Host"} }, func(o *Options) { o.AuthHeaders = []string{"X-DevDomain-To"} }},
		"authSkip":    {func(o *Options) { o.AuthSkip = []string{"/a b"} }, func(o *Options) { o.AuthSkip = []string{"/a?x"} }, func(o *Options) { o.AuthSkip = []string{"/{env.X}"} }},
		"authSignIn":  {func(o *Options) { o.AuthSignIn = "login" }, func(o *Options) { o.AuthSignIn = "//evil.test" }, func(o *Options) { o.AuthSignIn = "javascript:alert(1)" }, func(o *Options) { o.AuthSignIn = "/x?{env.DEVDOMAIN_HOST_TOKEN}" }, func(o *Options) { o.AuthSignIn = "/x\n}" }},
	} {
		for i, edit := range bad {
			if ps := Validate(site(edit), Ports{HTTP: 80, HTTPS: 443, UI: 8900}); len(ps) != 1 || ps[0].Field != "options."+field {
				t.Errorf("%s 第 %d 個得到 %v", field, i, ps)
			}
		}
	}
	c := site(func(o *Options) {
		o.AuthURL, o.AuthSignIn = " https://auth.example.com/verify?x=1 ", "/oauth2/sign_in?rd={url}"
		o.AuthHeaders, o.AuthSkip = []string{" X-User > Remote-User ", "", "Remote-Email", "Remote-Email"}, []string{"oauth2/*", " "}
	})
	if ps := Validate(c, Ports{HTTP: 80, HTTPS: 443}); len(ps) != 0 {
		t.Errorf("得到 %v", ps)
	}
	o := c.Sites[0].Options
	a, ask, err := o.AuthService()
	from, to := o.AuthNames()
	if got := fmt.Sprintf("%v %v %v %v %v %v %v", a.Scheme, a.Targets, ask, err, from, to, o.AuthSkip); got != "https [auth.example.com:443] /verify?x=1 <nil> [X-User Remote-Email] [Remote-User Remote-Email] [/oauth2/*]" {
		t.Errorf("得到 %s", got)
	}
	var old Site // 舊版的設定檔沒有這幾項
	if err := json.Unmarshal([]byte(`{"domains":["shop"]}`), &old); err != nil {
		t.Fatal(err)
	}
	old.normalize()
	if old.Options.AuthURL != "" || old.Options.AuthHeaders == nil || old.Options.AuthSkip == nil {
		t.Errorf("得到 %+v", old.Options)
	}
}
