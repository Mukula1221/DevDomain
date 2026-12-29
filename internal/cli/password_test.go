package cli

import (
	"regexp"
	"strings"
	"testing"
)

func TestPassword(t *testing.T) {
	s := open(t, nil)
	s.app.Engine.UI = false
	s.fails(1, "cmd 版沒有管理畫面", "password")
	s.app.Engine.UI = true
	s.fails(1, "還沒設密碼", "password", "token")
	s.fails(2, "用法", "password", "my-new-password") // 打在指令裡會留在終端機的紀錄

	l := s.app.Engine.Login
	out := s.ok("password")
	plain := strings.TrimSpace(regexp.MustCompile(`(?m)^  (\S+)$`).FindString(out))
	if _, err := l.Check(plain); err != nil || len(plain) < 20 {
		t.Errorf("印出來的要能登入：%v", err)
	}
	cookie, err := l.Begin(1e12)
	if err != nil {
		t.Fatal(err)
	}
	if again := s.ok("password"); strings.Contains(again, plain) || l.Signed(cookie) {
		t.Error("重設之後，舊的密碼和登入都要失效")
	}
	token := strings.TrimSpace(regexp.MustCompile(`(?m)^  (dd_\S+)$`).FindString(s.ok("password", "token")))
	if !l.Allows(token) {
		t.Error("印出來的 token 要能用")
	}
	contains(t, s.ok("password", "off"), "不用登入了")
	if on, _ := l.On(); on {
		t.Error("還在")
	}
	list := s.ok("events")
	contains(t, list, "設定管理畫面的密碼", "產生給程式用的 token", "拿掉管理畫面的密碼")
	if strings.Contains(list, plain) || strings.Contains(list, token) {
		t.Error("事件裡不能有密碼和 token")
	}
}
