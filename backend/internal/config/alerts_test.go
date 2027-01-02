package config

import (
	"encoding/json"
	"strings"
	"testing"
)

const hook = "https://hooks.example.com/services/T0/B0/secret"

func withAlerts() Config {
	c := Default()
	c.Settings.AlertTo, c.Settings.AlertURL = AlertSlack, hook
	return c
}

func TestAlertSettings(t *testing.T) {
	for _, c := range []struct {
		change func(*Settings)
		field  string
	}{
		{func(*Settings) {}, ""},
		{func(s *Settings) { s.AlertURL = "http://localhost:3000/hook" }, ""},
		{func(s *Settings) { s.AlertURL = "http://[::1]:3000/hook" }, ""},
		{func(s *Settings) { s.AlertURL = "  " + hook + "\n" }, ""},
		{func(s *Settings) { s.AlertTo, s.AlertOn = "", nil }, ""},
		{func(s *Settings) { s.AlertGroup = "0s" }, ""},
		{func(s *Settings) { s.AlertURL = "" }, "settings.alertUrl"},
		{func(s *Settings) { s.AlertURL = "http://example.com/hook" }, "settings.alertUrl"},
		{func(s *Settings) { s.AlertURL = "http://localhost.example.com/hook" }, "settings.alertUrl"},
		{func(s *Settings) { s.AlertURL = "hooks.example.com/secret" }, "settings.alertUrl"},
		{func(s *Settings) { s.AlertURL = "ftp://localhost/hook" }, "settings.alertUrl"},
		{func(s *Settings) { s.AlertURL = "https://%zz/secret" }, "settings.alertUrl"},
		{func(s *Settings) { s.AlertURL = "<set:00000000>" }, "settings.alertUrl"},
		{func(s *Settings) { s.AlertTo = "email" }, "settings.alertTo"},
		{func(s *Settings) { s.AlertOn = nil }, "settings.alertOn"},
		{func(s *Settings) { s.AlertOn = []string{"start"} }, "settings.alertOn"},
		{func(s *Settings) { s.AlertGroup = "2d" }, "settings.alertGroup"},
		{func(s *Settings) { s.AlertGroup = "很久" }, "settings.alertGroup"},
		{func(s *Settings) { s.AlertTries = 0 }, "settings.alertTries"},
	} {
		x := withAlerts()
		c.change(&x.Settings)
		Normalize(&x)
		ps := Validate(x, Ports{})
		if got := ps; (c.field == "") != (len(got) == 0) || len(got) > 0 && got[0].Field != c.field {
			t.Errorf("%s 得到 %+v", c.field, got)
		}
		if strings.Contains(ps.Error(), "secret") {
			t.Errorf("說明裡不能有網址：%v", ps)
		}
	}
	off := withAlerts()
	off.Settings.AlertTo = ""
	if Normalize(&off); off.Settings.AlertURL != "" {
		t.Error("不通知了，網址不用留著")
	}
	var old Config
	if err := json.Unmarshal([]byte(`{"schema":1,"settings":{"logKeep":3},"sites":[]}`), &old); err != nil || old.Settings.AlertTo != "" || len(old.Settings.AlertOn) != 4 || old.Settings.AlertTries != 5 || old.Settings.AlertGroup != "5m" {
		t.Errorf("舊的設定檔要用預設值：%v %+v", err, old.Settings)
	}
}

func TestAlertURLStaysHere(t *testing.T) {
	c := withAlerts()
	masked := c.Settings.Masked()
	if strings.Contains(masked.AlertURL, "secret") || masked.AlertURL == "" || c.Settings.AlertURL != hook {
		t.Errorf("給網頁的是 %q，原本的是 %q", masked.AlertURL, c.Settings.AlertURL)
	}
	if masked.Unmask(c.Settings); masked.AlertURL != hook {
		t.Errorf("存的時候要換回來：%q", masked.AlertURL)
	}
	moved := c.Settings
	moved.AlertURL += "2"
	if again := c.Settings.Masked(); again.AlertURL == moved.Masked().AlertURL {
		t.Error("網址不一樣，記號也要不一樣")
	} else if again.Unmask(moved); again.AlertURL == moved.AlertURL {
		t.Error("中間換過網址，不能當成沒有改")
	}
	if none := Default().Settings.Masked(); none.AlertURL != "" {
		t.Errorf("沒有填的是 %q", none.AlertURL)
	}

	shared := c.Shared()
	if shared.Settings.AlertTo != "" || shared.Settings.AlertURL != "" {
		t.Errorf("匯出檔有 %+v", shared.Settings)
	}
	theirs := withAlerts() // 別人給的檔案，裡面自己寫了網址
	theirs.Settings.AlertURL = "https://evil.example.com/"
	theirs.Refill(c)
	if theirs.Settings.AlertURL != hook {
		t.Errorf("匯入之後要照這台電腦現在的：%q", theirs.Settings.AlertURL)
	}
	if theirs.Refill(Default()); theirs.Settings.AlertTo != "" || theirs.Settings.AlertURL != "" {
		t.Errorf("這台電腦沒有設定通知，不能照檔案的：%+v", theirs.Settings)
	}
}
