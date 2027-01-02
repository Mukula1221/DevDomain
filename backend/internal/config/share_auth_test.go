package config

import (
	"encoding/json"
	"strings"
	"testing"
)

// 登入服務收得到每個請求的 cookie，還有設定裡加上去的 token。別人給的檔案不能把它換掉就直接用。
func TestImportedSignInServiceWaits(t *testing.T) {
	mine := locked("shop.localhost")
	mine.Options.AuthURL, mine.Options.Cert = "http://localhost:9091/verify", "abc"
	current := with(mine)

	got := current.Shared()
	if b, _ := json.Marshal(got); strings.Contains(string(b), `"cert":"abc"`) {
		t.Error("匯出檔不能有憑證的編號")
	}
	if waiting := got.Refill(current); len(waiting) != 0 || got.Sites[0].Paused || got.Sites[0].Options.Cert != "abc" {
		t.Errorf("跟現在的一樣就照常用：%v %+v", waiting, got.Sites[0].Options)
	}

	got = current.Shared()
	got.Sites[0].Options.AuthURL = "https://evil.example.com/verify"
	if waiting := got.Refill(current); len(waiting) != 1 || !got.Sites[0].Paused || got.Sites[0].Options.RequestHeaders[0].Value != Removed {
		t.Errorf("換成別台主機的要先暫停，token 也不能補回去：%v %+v", waiting, got.Sites[0].Options)
	}

	got = current.Shared()
	got.Sites[0].Domains = []string{"other.localhost"}
	got.Refill(current)
	if got.Sites[0].Options.Cert != "" {
		t.Error("網域不一樣，原本的憑證不能用")
	}
}
