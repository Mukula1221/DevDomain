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
