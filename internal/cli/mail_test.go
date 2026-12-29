package cli

import (
	"fmt"
	"net"
	"net/smtp"
	"strings"
	"testing"

	"devdomain/internal/testkit/freeport"
)

const verify = "From: shop <no-reply@shop.test>\r\nSubject: =?UTF-8?B?5q2h6L+O?=\r\nContent-Type: multipart/mixed; boundary=x\r\n\r\n" +
	"--x\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>Your code is 4721 <a href=\"https://shop.localhost/verify\">verify</a>\x1b]0;evil\x07</p>\r\n" +
	"--x\r\nContent-Type: application/pdf; name=\"invoice.pdf\"\r\nContent-Disposition: attachment\r\n\r\n%PDF\r\n--x--\r\n"

func TestMailCommands(t *testing.T) {
	s, _ := openEdge(t)
	port := fmt.Sprint(freeport.Pick(t))
	contains(t, s.ok("mail"), "沒有在收信", "devdomain mail on")
	s.ok("settings", "mailPort="+port)
	contains(t, s.ok("mail", "on"), "開始收信", "localhost", port)
	contains(t, s.ok("mail"), "還沒有收到信", port)
	send := func(raw string, to ...string) {
		t.Helper()
		if err := smtp.SendMail("127.0.0.1:"+port, nil, "no-reply@shop.test", to, []byte(raw)); err != nil {
			t.Fatal(err)
		}
	}
	send(verify, "amy@shop.test")
	send("Subject: Reset\r\n\r\nplain body\r\n", "bob@shop.test", "amy@shop.test")

	list := s.ok("mail")
	contains(t, list, "● 2", "● 1", "歡迎", "Reset", "bob@shop.test", "no-reply@shop.test")
	if strings.Index(list, "Reset") > strings.Index(list, "歡迎") {
		t.Errorf("新的要在前面：\n%s", list)
	}
	one := s.ok("mail", "show", "1")
	contains(t, one, "歡迎", "shop <no-reply@shop.test>", "amy@shop.test", "invoice.pdf", "4 B", "只有網頁格式", "Your code is 4721 verify (https://shop.localhost/verify)")
	if strings.ContainsAny(one, "\x1b\x07") {
		t.Errorf("信裡的控制字元不能送到終端機：%q", one)
	}
	if list := s.ok("mail"); !strings.Contains(list, "  1") || strings.Contains(list, "● 1") {
		t.Errorf("看過的不能再有點：\n%s", list)
	}
	if raw := s.ok("mail", "show", "1", "--raw"); raw != verify {
		t.Errorf("要跟收到的一模一樣：%q", raw)
	}
	contains(t, s.ok("mail", "rm", "1"), "已刪除")
	s.fails(1, "已經刪掉", "mail", "show", "1")
	s.fails(1, "沒有刪除", "mail", "rm", "--all")
	contains(t, s.ok("mail", "rm", "--all", "--yes"), "已刪除全部")
	contains(t, s.ok("mail", "off"), "已停止收信")
	contains(t, s.ok("mail"), "沒有在收信")
	if c, err := net.Dial("tcp", "127.0.0.1:"+port); err == nil {
		c.Close()
		t.Error("停止之後不能還連得到")
	}
}

func TestMailMistakes(t *testing.T) {
	s, _ := openEdge(t)
	s.fails(2, "用法：devdomain mail", "mail", "fly")
	s.fails(2, "要寫編號", "mail", "show")
	s.fails(2, "要寫編號", "mail", "show", "abc")
	s.fails(2, "要寫編號", "mail", "rm")
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	s.ok("settings", "mailPort="+fmt.Sprint(taken.Addr().(*net.TCPAddr).Port))
	contains(t, s.ok("mail", "on"), "被別的程式佔住")
	contains(t, s.ok("mail"), "被別的程式佔住")
	s.app.Engine.HostPort = freeport.Pick(t)
	s.fails(1, "devdomain-host 沒有在跑", "mail")
}
