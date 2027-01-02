package config

import (
	"testing"
	"time"

	"devdomain/lang"
)

// 畫面上數字和單位分開填，所以要說「1 秒到 30 分鐘」，不能說「1s 到 30m」。
func TestAmountsAreSpelledOut(t *testing.T) {
	for text, want := range map[Amount]string{"1s": "1 秒", "200ms": "200 毫秒", "30m": "30 分鐘", "24h": "24 小時", "825d": "825 天", "5MB": "5 MB", "100GB": "100 GB", "怪": "怪"} {
		if got := text.In(lang.Source); got != want {
			t.Errorf("%q 得到 %q", string(text), got)
		}
	}
	for d, want := range map[time.Duration]Amount{90 * time.Second: "90s", 2 * time.Minute: "2m", 48 * time.Hour: "2d", 1500 * time.Millisecond: "1500ms"} {
		if got := AmountOf(d); got != want {
			t.Errorf("%v 得到 %q", d, got)
		}
	}
	if one, two := Amount("1s").In("en"), Amount("2s").In("en"); one != "1 second" || two != "2 seconds" {
		t.Errorf("得到 %q %q", one, two)
	}
}

func TestLimitsAreExplained(t *testing.T) {
	base := func() Config { return Config{Settings: DefaultSettings()} }
	said := func(change func(*Settings)) map[string]string {
		c := base()
		change(&c.Settings)
		out := map[string]string{}
		for _, p := range Validate(c, Ports{}) {
			out[p.Field] = p.Message
		}
		return out
	}
	for _, x := range []struct {
		field, want string
		change      func(*Settings)
	}{
		{"settings.benchTimeout", "必須介於 1 秒到 5 分鐘", func(s *Settings) { s.BenchTimeout = "6m" }},
		{"settings.benchTimeout", "必須介於 1 秒到 5 分鐘", func(s *Settings) { s.BenchTimeout = "s" }},    // 數字刪掉了
		{"settings.benchTimeout", "時間格式例如 30s、5m、1h", func(s *Settings) { s.BenchTimeout = "很久" }}, // 只有指令打得出來
		{"settings.alertGroup", "必須介於 0 秒到 24 小時", func(s *Settings) { s.AlertGroup = "2d" }},
		{"settings.eventMaxSize", "必須介於 10 KB 到 100 MB", func(s *Settings) { s.EventMaxSize = "1GB" }},
		{"settings.inspectFile", "必須介於 1 MB 到 100 GB", func(s *Settings) { s.InspectFile = "GB" }},
		{"settings.inspectFile", "大小格式例如 10MB、512KB", func(s *Settings) { s.InspectFile = "大" }},
		{"settings.certLifetime", "必須大於 0", func(s *Settings) { s.CertLifetime = "h" }},
		{"settings.certLifetime", "必須大於 0", func(s *Settings) { s.CertLifetime = "0h" }},
		{"settings.logMaxSize", "必須大於 0", func(s *Settings) { s.LogMaxSize = "0MB" }},
		{"settings.idleTimeout", "必須填寫數字", func(s *Settings) { s.IdleTimeout = "m" }},
		{"settings.maxHeaderSize", "必須填寫數字", func(s *Settings) { s.MaxHeaderSize = "MB" }},
		{"settings.logKeep", "必須介於 1 到 1000000", func(s *Settings) { s.LogKeep = -1 }},
	} {
		if got := said(x.change)[x.field]; got != x.want {
			t.Errorf("%s 得到 %q，要的是 %q", x.field, got, x.want)
		}
	}
}
