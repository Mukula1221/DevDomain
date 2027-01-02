package caddyfile

import (
	"strings"
	"testing"
)

func TestLogFilesAreKept(t *testing.T) {
	c := newConfig(t, proxySite("shop", "5173"))
	for keep, want := range map[int]string{3: "roll_keep 3\n", 0: "roll_keep 1000000\n"} { // 0 是不刪除
		c.Settings.LogKeep = keep
		text := Render(c, testEnv).Text
		if got := strings.Count(text, want); got != 2 { // 連線記錄和 Caddy 自己的訊息
			t.Errorf("留 %d 份時，%q 出現 %d 次：\n%s", keep, want, got, text)
		}
		if got := strings.Count(text, "roll_keep_for 36500d\n"); got != 2 {
			t.Errorf("不寫的話，Caddy 會刪掉 90 天以前的。出現 %d 次", got)
		}
		adapt(t, text)
	}
}
