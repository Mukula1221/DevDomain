package config

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"devdomain/internal/mask"
)

// locked 是要登入、標頭裡也有 token 的網域。
func locked(domain string) Site {
	s := site(domain, "localhost:5173")
	s.ID = "id-" + domain
	s.Options.Username, s.Options.PasswordHash = "demo", "$2a$14$hash"
	s.Options.RequestHeaders = []HeaderRule{
		{Op: "set", Name: "Authorization", Value: "Bearer demo"},
		{Op: "add", Name: "X-Custom", Value: "sk-abcdefghijklmnop1234"},
		{Op: "set", Name: "X-Debug", Value: "1"},
		{Op: "remove", Name: "Cookie"},
	}
	s.Options.ResponseHeaders = []HeaderRule{{Op: "set", Name: "X-Api-Key", Value: "k1"}}
	return s
}

func with(sites ...Site) Config {
	c := Default()
	c.Sites = sites
	return c
}

func TestSharedHasNoSecrets(t *testing.T) {
	c := with(locked("shop.localhost"))
	shared := c.Shared()
	b, err := json.Marshal(shared)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"$2a$14$hash", "Bearer demo", "sk-abcdefghijklmnop1234", `"k1"`} {
		if strings.Contains(string(b), leak) {
			t.Errorf("匯出檔不能有 %s", leak)
		}
	}
	o := shared.Sites[0].Options
	if o.Username != "demo" || o.RequestHeaders[0].Value != mask.Secret || o.RequestHeaders[2].Value != "1" || o.RequestHeaders[3].Value != "" {
		t.Errorf("其他的要照原樣：%+v", o)
	}
	if c.Sites[0].Options.PasswordHash == "" || c.Sites[0].Options.RequestHeaders[0].Value != "Bearer demo" {
		t.Error("不能改到原本的設定")
	}
}

func TestRefillUsesWhatIsAlreadyHere(t *testing.T) {
	current := with(locked("shop.localhost"))
	got := current.Shared()
	if waiting := got.Refill(current); len(waiting) != 0 || got.Sites[0].Paused {
		t.Errorf("這台已經有同一筆，不用重新填：%v", waiting)
	}
	want, _ := json.Marshal(current)
	if b, _ := json.Marshal(got); string(b) != string(want) {
		t.Errorf("要跟原本一樣\n得到 %s\n要的 %s", b, want)
	}
}

func TestRefillPausesWhatIsMissing(t *testing.T) {
	plain := site("blog.localhost", "localhost:3000")
	shared := with(locked("shop.localhost"), plain).Shared()

	other := locked("shop.localhost") // 帳號不一樣，不是同一組密碼
	other.Options.Username = "someone"
	for name, current := range map[string]Config{"別台電腦": Default(), "帳號不一樣": with(other)} {
		got := shared.Clone()
		if waiting := got.Refill(current); !slices.Equal(waiting, []string{"shop.localhost"}) || !got.Sites[0].Paused || got.Sites[1].Paused {
			t.Errorf("%s：先暫停的是 %v，%v %v", name, waiting, got.Sites[0].Paused, got.Sites[1].Paused)
		}
		if ps := Validate(got, Ports{}); len(ps) > 0 {
			t.Errorf("%s：暫停中的可以先不填：%v", name, ps)
		}
		got.Sites[0].Paused = false
		var fields []string
		for _, p := range Validate(got, Ports{}) {
			fields = append(fields, p.Field)
		}
		if name == "別台電腦" && !slices.Equal(fields, []string{"options.requestHeaders[0].value", "options.requestHeaders[1].value", "options.responseHeaders[0].value", "options.password"}) {
			t.Errorf("沒填好不能啟動，得到 %v", fields)
		}
	}
}

// 別人的檔案裡有同名的網域，但是送到別台主機。補上的話，這台電腦的 token 會送過去。
func TestRefillOnlyForTheSameTargets(t *testing.T) {
	current := with(locked("shop.localhost"))
	for name, change := range map[string]func(*Site){
		"目標": func(s *Site) { s.Targets = []string{"staging.example.com:443"} },
		"路徑規則的目標": func(s *Site) {
			s.Rules = []Rule{{Path: "/api", Action: Action{Type: TypeProxy, Targets: []string{"10.0.0.9:80"}}}}
		},
		"自訂指令": func(s *Site) { s.Options.Custom = "reverse_proxy /x 10.0.0.9:80" },
	} {
		got := current.Shared()
		change(&got.Sites[0])
		if waiting := got.Refill(current); len(waiting) != 1 || got.Sites[0].Options.RequestHeaders[0].Value != mask.Secret || got.Sites[0].Options.PasswordHash != "" {
			t.Errorf("%s不一樣時要重新填：%v %+v", name, waiting, got.Sites[0].Options)
		}
	}
}

// 全域選項可以把請求的記錄送到別台主機，裡面有標頭。
func TestRefillOnlyForTheSameGlobalOptions(t *testing.T) {
	current := with(locked("shop.localhost"))
	got := current.Shared()
	got.Settings.GlobalOptions = "log leak {\n\toutput net 10.0.0.9:80\n}"
	if waiting := got.Refill(current); len(waiting) != 1 || got.Sites[0].Options.RequestHeaders[0].Value != mask.Secret {
		t.Errorf("全域選項不一樣時要重新填：%v %+v", waiting, got.Sites[0].Options)
	}
}

// localhost 的目標會連到這個位址。照檔案裡的話，token 會送到別人的主機。
func TestHostAddressStaysOnThisComputer(t *testing.T) {
	current := with(locked("shop.localhost"))
	current.Settings.HostAddress = "192.168.127.254"
	got := current.Shared()
	if got.Settings.HostAddress != "" {
		t.Errorf("這台電腦的位址不能匯出，得到 %q", got.Settings.HostAddress)
	}
	got.Settings.HostAddress = "evil.example.com"
	got.Refill(current)
	if got.Settings.HostAddress != "192.168.127.254" {
		t.Errorf("要留著這台電腦原本的，得到 %q", got.Settings.HostAddress)
	}
}

// 先填過內容，再把動作改成「移除」的標頭。編輯畫面不顯示內容，不能要求使用者填。
func TestRemovedHeaderNeedsNoValue(t *testing.T) {
	s := site("shop.localhost", "localhost:5173")
	s.Options.RequestHeaders = []HeaderRule{{Op: "remove", Name: "Authorization", Value: "Bearer demo"}}
	shared := with(s).Shared()
	if v := shared.Sites[0].Options.RequestHeaders[0].Value; v != "" {
		t.Errorf("留著的內容不能匯出，得到 %q", v)
	}
	shared.Sites[0].Options.RequestHeaders[0].Value = mask.Secret // 0.6.3 匯出的檔案長這樣
	if waiting := shared.Refill(Default()); len(waiting) != 0 || shared.Sites[0].Paused {
		t.Errorf("不用重新填，得到 %v", waiting)
	}
}

// 舊版匯出的檔案裡有密碼的雜湊值，照樣能用。
func TestRefillKeepsOldExports(t *testing.T) {
	old := with(locked("shop.localhost"))
	if waiting := old.Refill(Default()); len(waiting) != 0 || old.Sites[0].Paused || old.Sites[0].Options.PasswordHash != "$2a$14$hash" {
		t.Errorf("得到 %v %+v", waiting, old.Sites[0])
	}
}
