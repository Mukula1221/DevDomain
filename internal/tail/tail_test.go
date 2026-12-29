package tail

import "testing"

func TestTail(t *testing.T) {
	x := New(5)
	for _, part := range []string{"abc", "defg", "h"} {
		if n, err := x.Write([]byte(part)); n != len(part) || err != nil {
			t.Fatal(n, err)
		}
	}
	if x.String() != "defgh" {
		t.Errorf("只留最後 5 個，得到 %q", x)
	}
}
