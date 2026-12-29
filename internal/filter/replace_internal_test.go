package filter

import (
	"bytes"
	"math/rand/v2"
	"strings"
	"testing"
)

// 切在哪裡結果都要一樣，跟整段一次換掉相同。
func TestStageAcrossPieces(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	letters := []byte("aab<")
	random := func(n int) []byte {
		b := make([]byte, n)
		for i := range b {
			b[i] = letters[rng.IntN(len(letters))]
		}
		return b
	}
	for range 2000 {
		from, to, text := random(1+rng.IntN(4)), random(rng.IntN(5)), random(rng.IntN(60))
		s := &stage{from: from, to: to}
		var got []byte
		total := 0
		for rest := text; ; {
			n := min(len(rest), rng.IntN(9))
			out, count := s.feed(rest[:n], n == len(rest))
			got, total = append(got, out...), total+count
			if rest = rest[n:]; n == len(rest)+n && len(rest) == 0 {
				break
			}
		}
		if want := bytes.ReplaceAll(text, from, to); !bytes.Equal(got, want) || total != bytes.Count(text, from) {
			t.Fatalf("%q 裡的 %q 換成 %q：得到 %q（%d），要的是 %q", text, from, to, got, total, want)
		}
	}
}

// 只有可能是開頭的那幾個字才留著，持續推送的內容不會卡住。
func TestStageHoldsOnlyWhatMightMatch(t *testing.T) {
	s := &stage{from: []byte("hello"), to: []byte("bye")}
	if out, _ := s.feed([]byte("data: 1\n\n"), false); string(out) != "data: 1\n\n" {
		t.Errorf("得到 %q", out)
	}
	if out, _ := s.feed([]byte("data: hel"), false); string(out) != "data: " {
		t.Errorf("得到 %q", out)
	}
	if out, _ := s.feed([]byte("lo\n\n"), false); string(out) != "bye\n\n" {
		t.Errorf("得到 %q", out)
	}
}

func TestIsText(t *testing.T) {
	for kind, want := range map[string]bool{
		"text/html; charset=utf-8": true, "application/json": true, "application/problem+json": true, "image/svg+xml": true, "text/javascript": true, "application/javascript;charset=UTF-8": true,
		"": false, "image/png": false, "application/octet-stream": false, "font/woff2": false, "application/pdf": false, strings.ToUpper("text/css"): true, "text/html; charset": true,
	} {
		if got := isText(kind); got != want {
			t.Errorf("%q 得到 %v", kind, got)
		}
	}
}
