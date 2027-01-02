package term

import (
	"bytes"
	"testing"
)

func TestTableAlignsChinese(t *testing.T) {
	var b bytes.Buffer
	Table(&b, [][]string{{"狀態", "a"}, {"ok", "b"}}, nil)
	if b.String() != "狀態  a\nok    b\n" {
		t.Errorf("得到 %q", b.String())
	}
}

func TestSize(t *testing.T) {
	for n, want := range map[int64]string{0: "0 B", 512: "512 B", 1000: "1.0 KB", 12_600: "13 KB", 3_500_000: "3.5 MB", 7_000_000_000: "7.0 GB"} {
		if got := Size(n); got != want {
			t.Errorf("%d 得到 %q，要的是 %q", n, got, want)
		}
	}
}

func TestClean(t *testing.T) {
	if got := Clean("a\x1b[31mb\x07\r\n\tc\u009b2J中文"); got != "a[31mb\n\tc2J中文" {
		t.Errorf("得到 %q", got)
	}
}
