package command

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestCommandLine(t *testing.T) {
	cases := map[string][]string{
		"npm run dev -- --turbo":    {"npm", "run", "dev", "--", "--turbo"},
		"npm run dev -- --host a&b": {"npm run dev -- --host a&b"}, // 只有一個時，當成整行指令
	}
	if runtime.GOOS == "windows" {
		cases[`node "my app.js" "a&b"`] = []string{"node", "my app.js", "a&b"}
		cases[`node "say \"hi\""`] = []string{"node", `say "hi"`}
	} else {
		cases[`node 'my app.js' 'a&b'`] = []string{"node", "my app.js", "a&b"}
		cases[`node 'it'\''s'`] = []string{"node", "it's"}
	}
	for want, args := range cases {
		if got := commandLine(args); got != want {
			t.Errorf("%q 得到 %s，要的是 %s", args, got, want)
		}
	}
	file := filepath.Join(t.TempDir(), "my server"+strconv.Itoa(1))
	if err := os.WriteFile(file, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := commandLine([]string{file}); got == file || !strings.Contains(got, file) {
		t.Errorf("路徑有空白的執行檔要加引號，得到 %s", got)
	}
}
