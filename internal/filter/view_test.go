package filter

import (
	"encoding/json"
	"strings"
	"testing"
)

// 空的訊息也是一則。寫成 null 的話，網頁解不開會整個當掉。
func TestEmptyMessage(t *testing.T) {
	f := &Filter{}
	f.records.limit(10, 1000, 1e6)
	r := f.records.begin(&record{id: "a"})
	f.records.say(r, message{Kind: "text"})
	all, _ := f.Messages("a", 0)
	b, err := json.Marshal(all)
	if err != nil || len(all) != 1 || !strings.Contains(string(b), `"data":""`) {
		t.Errorf("得到 %s, %v", b, err)
	}
}

func TestUnpack(t *testing.T) {
	for _, c := range []struct {
		encoding  string
		clean, ok bool
	}{{"", true, true}, {"identity", true, true}, {"br", false, false}, {"gzip", false, false}} {
		if out, clean, ok := unpack([]byte("plain"), c.encoding); clean != c.clean || ok != c.ok || (ok && string(out) != "plain") {
			t.Errorf("%q 得到 %q %v %v", c.encoding, out, clean, ok)
		}
	}
}
