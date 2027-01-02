package login

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const good = "correct horse 電池"

func open(t *testing.T) (*Login, *time.Time) {
	t.Helper()
	now := time.Now()
	l := Open(filepath.Join(t.TempDir(), "login.json"))
	l.now = func() time.Time { return now }
	l.rounds = 1000 // 真的次數每次要等很久，另外測
	return l, &now
}

func set(t *testing.T, l *Login) {
	t.Helper()
	if err := l.Set(good); err != nil {
		t.Fatal(err)
	}
}

func enter(t *testing.T, l *Login) string {
	t.Helper()
	if wait, err := l.Check(good); err != nil || wait != 0 {
		t.Fatalf("得到 %v %v", wait, err)
	}
	cookie, err := l.Begin(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return cookie
}

func TestOffByDefault(t *testing.T) {
	l, _ := open(t)
	if on, err := l.On(); on || err != nil {
		t.Errorf("得到 %v %v", on, err)
	}
	if l.Signed("") || l.Signed("x") || l.Allows("") || l.Allows("x") {
		t.Error("沒有設密碼時，沒有一個 cookie 或 token 是對的")
	}
	if _, err := l.Check(""); err == nil {
		t.Error("沒有設密碼時，空白不能當成對的")
	}
}

func TestPassword(t *testing.T) {
	l, _ := open(t)
	for _, short := range []string{"", "1234567", "電池電池電池電", strings.Repeat("x", 201)} {
		if err := l.Set(short); err == nil {
			t.Errorf("%q 不能當密碼", short)
		}
	}
	set(t, l)
	if on, _ := l.On(); !on {
		t.Error("設好了")
	}
	if _, err := l.Check(good + " "); err != ErrWrong {
		t.Errorf("得到 %v", err)
	}
	cookie := enter(t, l)
	if !l.Signed(cookie) || l.Signed(cookie+"x") || l.Signed("") {
		t.Error("只有發出去的那個 cookie 是對的")
	}
	// 指令是另外一個程式，改了檔案，正在跑的要馬上知道
	other := Open(l.file)
	other.rounds = 1000
	if err := other.Set("another password"); err != nil {
		t.Fatal(err)
	}
	if l.Signed(cookie) {
		t.Error("改密碼之後，原本登入的要失效")
	}
	if _, err := l.Check(good); err != ErrWrong {
		t.Errorf("舊的密碼得到 %v", err)
	}
	if err := l.Off(); err != nil {
		t.Fatal(err)
	}
	if on, _ := l.On(); on {
		t.Error("拿掉了")
	}
}

func TestSignInEnds(t *testing.T) {
	l, now := open(t)
	set(t, l)
	a, b := enter(t, l), enter(t, l)
	if err := l.End(a); err != nil || l.Signed(a) || !l.Signed(b) {
		t.Errorf("登出只影響這一個 %v", err)
	}
	*now = now.Add(time.Hour)
	if l.Signed(b) {
		t.Error("過期了不能用")
	}
	for range mostSessions + 10 {
		enter(t, l)
	}
	if data, _ := l.read(); len(data.Sessions) != mostSessions {
		t.Errorf("記了 %d 個", len(data.Sessions))
	}
}

func TestToken(t *testing.T) {
	l, _ := open(t)
	set(t, l)
	first, err := l.NewToken()
	if err != nil || len(first) < 26 || !l.Allows(first) || l.Allows(first[1:]) || l.Signed(first) {
		t.Fatalf("得到 %v，token 不能當成登入", err)
	}
	second, _ := l.NewToken()
	if l.Allows(first) || !l.Allows(second) {
		t.Error("產生新的之後，舊的要失效")
	}
	if err := l.Set("another password"); err != nil || !l.Allows(second) {
		t.Errorf("改密碼不用重新設定每個程式 %v", err)
	}
	if err := l.DropToken(); err != nil || l.Allows(second) {
		t.Errorf("刪掉之後不能用 %v", err)
	}
}

// 一直試的要越等越久，等的時候密碼對了也不收，不然等於沒有等。
func TestSlowsDown(t *testing.T) {
	l, now := open(t)
	set(t, l)
	cookie := enter(t, l)
	for i := range 3 {
		if wait, err := l.Check("wrong password"); err != ErrWrong || wait != 0 {
			t.Fatalf("第 %d 次得到 %v %v", i+1, wait, err)
		}
	}
	for _, want := range []time.Duration{1, 2, 4, 8, 16, 32, 60, 60} {
		wait, err := l.Check(good)
		if err != ErrWait || wait != want*time.Second {
			t.Fatalf("要等 %ds，得到 %v %v", want, wait, err)
		}
		*now = now.Add(wait)
		if want == 60 {
			break
		}
		if _, err := l.Check("wrong password"); err != ErrWrong {
			t.Fatalf("等完可以再試，得到 %v", err)
		}
	}
	if !l.Signed(cookie) {
		t.Error("已經登入的不受影響")
	}
	enter(t, l)
	if wait, err := l.Check("wrong password"); err != ErrWrong || wait != 0 {
		t.Errorf("對過一次就重新算，得到 %v %v", wait, err)
	}
}

func TestFileHasNoSecrets(t *testing.T) {
	l, _ := open(t)
	set(t, l)
	cookie := enter(t, l)
	token, _ := l.NewToken()
	b, err := os.ReadFile(l.file)
	if err != nil {
		t.Fatal(err)
	}
	for what, secret := range map[string]string{"密碼": good, "cookie": cookie, "token": token} {
		if strings.Contains(string(b), secret) {
			t.Errorf("檔案裡有%s的原文", what)
		}
	}
	if info, _ := os.Stat(l.file); info.Mode().Perm() != 0o600 {
		t.Errorf("權限是 %v", info.Mode())
	}
}

// 檔案壞掉時不能當成沒有密碼，不然弄壞檔案就能進來。
func TestBrokenFile(t *testing.T) {
	l, _ := open(t)
	set(t, l)
	if err := os.WriteFile(l.file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if on, err := l.On(); !on || err == nil {
		t.Errorf("得到 %v %v", on, err)
	}
	if _, err := l.NewToken(); err == nil {
		t.Error("不能趁這時候把密碼蓋掉")
	}
	if on, _ := l.On(); !on {
		t.Error("還是要登入")
	}
	if err := l.Set(good); err != nil { // 用指令重設就會好
		t.Fatal(err)
	}
	if on, err := l.On(); !on || err != nil {
		t.Errorf("得到 %v %v", on, err)
	}
}

// 真的用的次數照 OWASP 的建議，而且不能讓人等太久。
func TestRealRounds(t *testing.T) {
	l := Open(filepath.Join(t.TempDir(), "login.json"))
	set(t, l)
	var data stored
	b, _ := os.ReadFile(l.file)
	if err := json.Unmarshal(b, &data); err != nil || data.Password.Rounds != 600_000 || len(data.Password.Salt) < 16 {
		t.Errorf("得到 %+v %v", data.Password, err)
	}
	began := time.Now()
	if _, err := l.Check(good); err != nil {
		t.Fatal(err)
	}
	t.Logf("檢查一次花 %v", time.Since(began))
}
