package stacks

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// compose 讀內容時會打開的才擋。哪些會打開是用真的 compose 試出來的。
func TestOnlyLocal(t *testing.T) {
	web := func(more string) string { return "services:\n  web:\n    image: nginx\n" + more }
	for name, c := range map[string]struct {
		text string
		says string // 要說是哪一個，空白是不擋
	}{
		"include":        {"include:\n  - \\\\nas\\s\\x.yaml\n" + web(""), "nas"},
		"寫在同一行":          {`include: [a.yaml, "//nas/s/x.yaml"]`, "nas"},
		"include 的 .env": {"include:\n- path: a.yaml\n  env_file: \\\\nas\\s\\x.env\n", "nas"},
		"include 的資料夾":   {"include:\n  - path: a.yaml\n    project_directory: '\\\\nas\\s'\n", "nas"},
		"extends":        {"services:\n  web:\n    extends:\n      # 說明\n\n      file: \\\\nas\\s\\x.yaml\n", "nas"},
		"env_file":       {web("    env_file: //nas/s/x.env\n"), "nas"},
		"label_file":     {web("    label_file:\n      - \\/nas/s/x.env\n"), "nas"},
		"換行":             {web("    env_file: >-\n      \\\\nas\\s\\x.env\n"), "nas"},
		"JSON":           {`{"services":{"web":{"env_file":"\\\\nas\\s\\x.env"}}}`, "nas"},
		"寫成編碼":           {web(`    env_file: "\x5c\u005Cnas\x5cs\x5cx.env"` + "\n"), "nas"},
		"預設值":            {web("    env_file: ${NOPE:-\\\\nas\\s}\\x.env\n"), "nas"},
		"空的變數":           {web("    env_file: /${NOPE}/nas/s/x.env\n"), "nas"},
		".env 裡的變數":      {web("    env_file: $SHARE/x.env\n"), "env_file: $SHARE/x.env"},
		"寫在別的地方":         {"x-env: &env\n  - //nas/s/x.env\n" + web("    env_file: *env\n"), "nas"},
		"引用的檔案":          {"include:\n  - path: sub/bad.yaml\n", "nas"},
		"引用的檔案，從別的資料夾算":      {"include:\n  - path: two.yaml\n    project_directory: sub\n", "nas"},
		"引用的檔名有空白":           {"services:\n  web:\n    extends:\n      file: ./my files/bad.yaml\n      service: x\n", "nas"},
		"一般的":                {"include:\n  - a.yaml\n  - https://example.com/x.git\n" + web("    env_file: .env\n    volumes:\n      - //var/run/docker.sock:/var/run/docker.sock\n"), ""},
		"volume、建置和環境變數不會打開": {"services:\n  web:\n    build: \\\\nas\\s\n    environment:\n      SHARE: \\\\nas\\s\n    command: [ls, //nas/s]\nvolumes:\n  data:\n    driver_opts:\n      type: cifs\n      device: //nas/s\n", ""},
		"註解":         {"# include: //nas/s/x.yaml\n" + web(""), ""},
		"WSL 在這台電腦上": {web("    env_file: \\\\wsl.localhost\\Ubuntu\\home\\me\\x.env\n"), ""},
	} {
		folder := t.TempDir()
		at := func(name string) string { return filepath.Join(folder, name) }
		put(t, at("compose.yaml"), c.text)
		put(t, at(".env"), "SHARE=\\\\nas\\s\n")
		put(t, at("a.yaml"), "services: {}\n")
		put(t, at("two.yaml"), "include: [deep.yaml]\n")
		for _, bad := range []string{"sub/bad.yaml", "sub/deep.yaml", "my files/bad.yaml"} {
			put(t, at(bad), "include:\n  - ../a.yaml\n  - //nas/s/x.yaml\n")
		}
		err := OnlyLocal([]string{at("compose.yaml")})
		if (err != nil) != (c.says != "") || (err != nil && !strings.Contains(err.Error(), c.says)) {
			t.Errorf("%s得到 %v", name, err)
		}
	}
}

func TestOnlyLocalReadsEveryFile(t *testing.T) {
	folder := t.TempDir()
	first, second := filepath.Join(folder, "compose.yaml"), filepath.Join(folder, "compose.override.yaml")
	put(t, first, "include: [compose.yaml]\n") // 引用自己也不能一直看下去
	put(t, second, "include: [//nas/s/x.yaml]\n")
	if err := OnlyLocal([]string{first}); err != nil {
		t.Error(err)
	}
	if OnlyLocal([]string{first, second}) == nil {
		t.Error("一起讀的 override 也要看")
	}
	if err := OnlyLocal([]string{filepath.Join(folder, "nope.yaml")}); err != nil {
		t.Errorf("沒有這個檔案時由 compose 說，得到 %v", err)
	}
}

// 變數一層包一層的話，全部換掉會大到把記憶體用完。
func TestOnlyLocalBomb(t *testing.T) {
	for name, text := range map[string]string{"一行": "include: [$A]\n", "很多別名": "include: [" + strings.Repeat("*a,", 50000) + "$A]\n" + strings.Repeat("x: 1\n", 50000), "很多行": "include:\n" + strings.Repeat("  - $A\n", 50000)} {
		folder := t.TempDir()
		file := filepath.Join(folder, "compose.yaml")
		put(t, file, text)
		put(t, filepath.Join(folder, ".env"), "A="+strings.Repeat("$A", 5000)+"\n")
		began := time.Now()
		if OnlyLocal([]string{file}) == nil {
			t.Errorf("%s：看不完的要擋", name)
		}
		if took := time.Since(began); took > 2*time.Second {
			t.Errorf("%s花了 %s", name, took)
		}
	}
}

// 整個專案本來就放在網路資料夾的，是使用者自己選的那一台。
func TestFar(t *testing.T) {
	for _, c := range []struct {
		path, file string
		want       bool
	}{
		{`\\nas\s\web/Dockerfile`, `C:\work\compose.yaml`, true},
		{`\\NAS\s\web/Dockerfile`, `\\nas\work\compose.yaml`, false},
		{`\\other\s\Dockerfile`, `\\nas\work\compose.yaml`, true},
		{`C:\work\Dockerfile`, `C:\work\compose.yaml`, false},
		{"/work/Dockerfile", "/work/compose.yaml", false},
		{"https://example.com/x.git/Dockerfile", "/work/compose.yaml", false},
	} {
		if got := Far(c.path, c.file); got != c.want {
			t.Errorf("%s 得到 %v", c.path, got)
		}
	}
}
