package mask

import (
	"math/rand/v2"
	"strings"
	"testing"
)

// slow 每一種都真的找一次，不先看有沒有可能。
func slow(s string) string {
	for _, step := range steps {
		s = step.hide(s)
	}
	return s
}

// 先看一眼就跳過的，結果要跟真的找一次一樣。少遮了會把密碼送出去。
func TestSkippingChangesNothing(t *testing.T) {
	pieces := []string{
		"password", "PassWord", "passwd", "pwd", "passphrase", "secret", "SECRET", "密碼", "DB_PASS", "smtpPass", "bypass", "token", "credential", "session", "session_id", "sessionid", "api_key", "apikey", "ACCESS-KEY", "monkey",
		"authorization", "Authorization", "proxy-authorization", "cookie", "Set-Cookie", "bearer", "Bearer ", "basic", "ntlm", "pa\u017f\u017fword", "to\u212aen", "\u017fecret",
		":", "=", "：", "＝", ": ", "=\"", "\"", "'", "\\\"", " ", "\n", ";", "&", "?", "&code=", "?key=", "?sig=", "&jwt=", "-", "--", "--password ", "--db-token ", "/", "://", "https://", "@", ".", ",", "{", "}", "<", ">",
		"hunter2", "abc123def456ghi789", "0123456789abcdef", "ZGVtbzpkZW1v", "null", "required", "demo", "example.com", "demo@example.com", "git@github.com", "user:pw@db", "eyJhbGciOiJI.eyJzdWIiOiJk.c2ln", "ew0KhbGciOiJI.eyJzdWIiOiJk",
		"sk-ant-api03-abcdefghijklmnop", "ghp_abcdefghijklmnopqrstuvwxyz012345", "github_pat_abcdefghijklmnopqrstuv", "glpat-abcdefghijklmnop1234", "npm_abcdefghijklmnopqrstuvwxyz012345", "xoxb-1234567890-ab", "AKIAABCDEFGHIJKLMNOP", "AIzaabcdefghijklmnopqrstuvwxyz012345",
		"-----BEGIN PRIVATE KEY-----\nMIIabc", "-----END PRIVATE KEY-----", "0912-345-678", "0912345678", "+886 912 345 678", "A123456789", "A223456781", "4111 1111 1111 1111", "378282246310005", "5555-5555-5555-4444", "1766822400000",
	}
	rng := rand.New(rand.NewPCG(3, 4))
	for range 20_000 {
		var b strings.Builder
		for range 1 + rng.IntN(7) {
			b.WriteString(pieces[rng.IntN(len(pieces))])
		}
		if fast, want := Text(b.String()), slow(b.String()); fast != want {
			t.Fatalf("%q\n跳過之後 %q\n真的找一次 %q", b.String(), fast, want)
		}
	}
}

func BenchmarkRequest(b *testing.B) {
	for b.Loop() {
		Text("/api/orders/42?page=2&sort=price\nhttps://shop.localhost/orders\nMozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36")
	}
}
