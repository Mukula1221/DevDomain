package config

import (
	"encoding/json"
	"testing"
)

func TestShareSettings(t *testing.T) {
	for field, values := range map[string][]string{"shareFor": {"30s", "25h", "x", ""}, "shareAddress": {"0.0.0.0", "::", "shop.localhost", "224.0.0.1", "192.168.1"}} {
		for _, v := range values {
			c := Default()
			if field == "shareFor" {
				c.Settings.ShareFor = v
			} else {
				c.Settings.ShareAddress = v
			}
			Normalize(&c)
			if ps := Validate(c, Ports{}); len(ps) != 1 || ps[0].Field != "settings."+field {
				t.Errorf("%s=%s 得到 %v", field, v, ps)
			}
		}
	}
	var c Config // 舊版的設定檔沒有這兩個
	if err := json.Unmarshal([]byte(`{"schema":1,"settings":{"logKeep":7},"sites":[]}`), &c); err != nil {
		t.Fatal(err)
	}
	if c.Settings.ShareFor != "1h" || c.Settings.ShareAddress != "" {
		t.Errorf("得到 %+v", c.Settings)
	}
	c.Settings.ShareFor, c.Settings.ShareAddress = " 90 m", " 192.168.1.5 "
	Normalize(&c)
	if ps := Validate(c, Ports{}); len(ps) != 0 || c.Settings.ShareAddress != "192.168.1.5" {
		t.Errorf("得到 %v %+v", ps, c.Settings)
	}
}
