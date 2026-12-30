package sdk

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// 測試的執行檔改名成 dotnet 或 node，就是假的工具。旁邊的 answer 檔寫著要回答什麼，空白代表沒有可以用的版本。
func TestMain(m *testing.M) {
	exe, _ := os.Executable()
	if name := strings.TrimSuffix(filepath.Base(exe), ".exe"); name == "dotnet" || name == "node" {
		b, _ := os.ReadFile(filepath.Join(filepath.Dir(exe), "answer"))
		if len(b) == 0 {
			os.Exit(1)
		}
		fmt.Println(string(b))
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func write(t *testing.T, file, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// tool 放一個假的工具，回傳它的資料夾。
func tool(t *testing.T, dir, name, answer string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	from, err := os.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer from.Close()
	write(t, filepath.Join(dir, "answer"), answer)
	to, err := os.OpenFile(filepath.Join(dir, name+suffix), os.O_CREATE|os.O_WRONLY, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	defer to.Close()
	if _, err := io.Copy(to, from); err != nil {
		t.Fatal(err)
	}
	return dir
}

// computer 是一台假的電腦，什麼都沒裝。
type computer struct {
	t             *testing.T
	home, project string
	path          []string
	more          []string
}

func newComputer(t *testing.T) *computer {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &computer{t: t, home: filepath.Join(root, "home"), project: filepath.Join(root, "shop")}
}

func (c *computer) base() []string {
	return append([]string{
		"PATH=" + strings.Join(c.path, string(os.PathListSeparator)), "HOME=" + c.home, "USERPROFILE=" + c.home,
		"LOCALAPPDATA=" + filepath.Join(c.home, "Local"), "APPDATA=" + filepath.Join(c.home, "Roaming"), "ProgramFiles=" + filepath.Join(c.home, "Programs"),
	}, c.more...)
}

func (c *computer) prepare(command, own string) (Ready, error) {
	return Prepare(c.t.Context(), c.base(), Launch{Folder: filepath.Join(c.project, "web"), Root: c.project, Command: command, Env: own})
}

func value(env []string, name string) string {
	out := ""
	for _, x := range env {
		if k, v, _ := strings.Cut(x, "="); k == name {
			out = v
		}
	}
	return out
}

// first 是 PATH 最前面的資料夾，沒有動過是空白。
func first(r Ready) string {
	dir, _, _ := strings.Cut(value(r.Env, "PATH"), string(os.PathListSeparator))
	return dir
}

func (c *computer) userDotnet() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(c.home, "Local", "Microsoft", "dotnet")
	}
	return filepath.Join(c.home, ".dotnet")
}

func TestDotnet(t *testing.T) {
	c := newComputer(t)
	write(t, filepath.Join(c.project, "web", "x.txt"), "")
	wrong := tool(t, filepath.Join(c.home, "wrong"), "dotnet", "")
	write(t, filepath.Join(wrong, "sdk", "11.0.101", "dotnet.dll"), "")
	write(t, filepath.Join(wrong, "sdk", "10.0.403", "leftover.txt"), "") // 移除之後留下來的空資料夾
	c.path = []string{wrong}

	if r, err := c.prepare("dotnet run", ""); err != nil || len(r.Env) != 0 {
		t.Errorf("沒有 global.json 就不用挑：%+v %v", r, err)
	}
	write(t, filepath.Join(c.project, "global.json"), `{ // 註解
		"sdk": { "version": "10.0.100", "rollForward": "latestFeature" } }`)
	_, err := c.prepare("dotnet run", "")
	if err == nil || !strings.Contains(err.Error(), "這個專案需要 .NET SDK 10.0.100，這台電腦只有 11.0.101") {
		t.Errorf("要說缺什麼，得到 %v", err)
	}
	if r, err := c.prepare("npm run dev", ""); err != nil || len(r.Env) != 0 {
		t.Errorf("不是 dotnet 的不用管：%+v %v", r, err)
	}
	if _, err := c.prepare(`"`+filepath.Join(wrong, "dotnet"+suffix)+`" run`, ""); err != nil {
		t.Errorf("寫了完整路徑就照使用者的：%v", err)
	}

	right := tool(t, c.userDotnet(), "dotnet", "10.0.405")
	for _, command := range []string{"dotnet run", "dotnet watch", "cd api && dotnet run"} {
		r, err := c.prepare(command, "")
		if err != nil || first(r) != right || value(r.Env, "DOTNET_ROOT") != right || r.Using.String() != ".NET SDK 10.0.405" || !strings.HasSuffix(value(r.Env, "PATH"), wrong) {
			t.Errorf("%s：要換成使用者資料夾的那一套：%+v %v", command, r, err)
		}
	}
	if r, err := c.prepare("dotnet run", "PATH="+wrong); err != nil || value(r.Env, "PATH") != wrong || value(r.Env, "DOTNET_ROOT") != "" {
		t.Errorf("使用者自己填了 PATH 就不挑：%+v %v", r, err)
	}
	c.path = []string{right, wrong}
	if r, err := c.prepare("dotnet run", ""); err != nil || len(r.Env) != 0 || r.Using.String() != "" {
		t.Errorf("PATH 上的就可以用，不用換：%+v %v", r, err)
	}
	c.path = nil
	if err := os.RemoveAll(right); err != nil {
		t.Fatal(err)
	}
	if _, err := c.prepare("dotnet run", ""); err == nil || !strings.Contains(err.Error(), "這台電腦尚未安裝") {
		t.Errorf("一個都沒有時得到 %v", err)
	}
}

func TestNode(t *testing.T) {
	c := newComputer(t)
	c.path = []string{tool(t, filepath.Join(c.home, "node"), "node", "v26.15.1")}
	web := filepath.Join(c.project, "web")
	write(t, filepath.Join(web, "package.json"), `{}`)
	at := func(dir string) string { // 每種工具放執行檔的地方，Windows 沒有 bin 這一層
		if runtime.GOOS == "windows" {
			return dir
		}
		return filepath.Join(dir, "bin")
	}
	nvm := filepath.Join(c.home, "nvm")
	c.more = []string{"NVM_HOME=" + nvm, "NVM_DIR=" + nvm, "FNM_DIR=" + filepath.Join(c.home, "fnm"), "VOLTA_HOME=" + filepath.Join(c.home, "volta")}
	old := tool(t, at(filepath.Join(nvm, "v22.9.0")), "node", "v22.9.0")
	newer := tool(t, at(filepath.Join(c.home, "fnm", "node-versions", "v22.11.0", "installation")), "node", "v22.11.0")
	volta := tool(t, at(filepath.Join(c.home, "volta", "tools", "image", "node", "20.1.0")), "node", "v20.1.0")
	deep := tool(t, at(filepath.Join(nvm, "installs", "node", "v18.20.4")), "node", "v18.20.4")
	write(t, filepath.Join(nvm, "v21.0.0", "broken.txt"), "") // 沒裝完的

	for name, x := range map[string]struct{ file, body, want, fails string }{
		"沒有寫版本":                {"", "", "", ""},
		"PATH 上的就符合":           {".nvmrc", "26", "", ""},
		"大版本用最新的":              {".nvmrc", "v22\n", newer, ""},
		"寫到小版本":                {".node-version", "22.9.0", old, ""},
		"大版本不能只比開頭":            {".nvmrc", "2", "", "這個專案需要 Node 2（.nvmrc），這台電腦只有 18.20.4、20.1.0、22.9.0、22.11.0、26.15.1"},
		"package.json 的 volta": {"package.json", `{"volta":{"node":"20.1.0"}}`, volta, ""},
		"新版 nvm 多一層資料夾":        {".nvmrc", "18 # 舊系統", deep, ""},
		"要上網才知道是哪一版":           {".nvmrc", "lts/*", "", ""},
		"沒裝的":                  {".nvmrc", "21", "", "執行 nvm install 21"},
	} {
		if x.file != "" {
			write(t, filepath.Join(web, x.file), x.body)
		}
		r, err := c.prepare("npm run dev", "")
		switch {
		case x.fails != "":
			if err == nil || !strings.Contains(err.Error(), x.fails) {
				t.Errorf("%s：得到 %v", name, err)
			}
		case err != nil || first(r) != x.want:
			t.Errorf("%s：得到 %q %v，要的是 %q", name, first(r), err, x.want)
		}
		if x.file == "package.json" {
			write(t, filepath.Join(web, x.file), `{}`)
		} else if x.file != "" {
			os.Remove(filepath.Join(web, x.file))
		}
	}

	// 寫在專案最上層的也算，不能再往上找
	write(t, filepath.Join(filepath.Dir(c.project), ".nvmrc"), "20")
	if r, err := c.prepare("npm run dev", ""); err != nil || first(r) != "" {
		t.Errorf("專案外面的不算：%+v %v", r, err)
	}
	write(t, filepath.Join(c.project, ".nvmrc"), "20")
	if r, err := c.prepare("npm run dev", ""); err != nil || first(r) != volta || r.Using.String() != "Node 20.1.0" {
		t.Errorf("專案最上層的要算：%+v %v", r, err)
	}
}

func TestPython(t *testing.T) {
	c := newComputer(t)
	c.path = []string{filepath.Join(c.home, "bin")}
	venv := filepath.Join(c.project, ".venv")
	bin := filepath.Join(venv, map[bool]string{true: "Scripts", false: "bin"}[runtime.GOOS == "windows"])
	write(t, filepath.Join(c.project, "web", "app.py"), "")
	write(t, filepath.Join(bin, "uvicorn"+suffix), "")
	if r, err := c.prepare("uvicorn app:app --port {port}", ""); err != nil || first(r) != "" {
		t.Errorf("不是真的虛擬環境：%+v %v", r, err)
	}
	write(t, filepath.Join(venv, "pyvenv.cfg"), "")
	r, err := c.prepare("uvicorn app:app --port {port}", "")
	if err != nil || first(r) != bin || value(r.Env, "VIRTUAL_ENV") != venv || r.Using.String() != ".venv 的 Python" {
		t.Errorf("要用專案的虛擬環境：%+v %v", r, err)
	}
	if r, err := c.prepare("go run .", ""); err != nil || first(r) != "" {
		t.Errorf("虛擬環境裡沒有的指令不用管：%+v %v", r, err)
	}
}

func TestOwnVariables(t *testing.T) {
	c := newComputer(t)
	c.path = []string{"tools"}
	ref := func(name string) string {
		if runtime.GOOS == "windows" {
			return "%" + name + "%"
		}
		return "$" + name
	}
	r, err := c.prepare("java -jar app.jar", "JAVA_HOME=/jdk 21\n\nPATH="+ref("JAVA_HOME")+"/bin;"+ref("PATH")+"\r\nTOKEN=a=b\nKEEP="+ref("NOT_THERE")+"\n")
	want := []string{"JAVA_HOME=/jdk 21", "PATH=/jdk 21/bin;tools", "TOKEN=a=b", "KEEP=" + ref("NOT_THERE")}
	if err != nil || !slices.Equal(r.Env, want) {
		t.Errorf("得到 %q %v，要的是 %q", r.Env, err, want)
	}
	for text, line := range map[string]string{"A=1\nJAVA_HOME": "第 2 行", "=x": "第 1 行", "A B=1": "第 1 行"} {
		if err := Check(text); err == nil || !strings.Contains(err.Error(), line) {
			t.Errorf("%q 要說是%s，得到 %v", text, line, err)
		}
	}
	if err := Check("A=\nProgramFiles(x86)=C:\\x\n"); err != nil {
		t.Errorf("這樣寫沒有錯：%v", err)
	}
}

func TestSet(t *testing.T) {
	for name, x := range map[string]struct{ text, name, value, want string }{
		"加一個":     {"A=1", "B", "2", "A=1\nB=2"},
		"第一個":     {"", "A", "1", "A=1"},
		"換掉原本的":   {"A=1\r\nB=2\n", "A", "x=y", "A=x=y\nB=2"},
		"拿掉":      {"A=1\nB=2", "A", "", "B=2"},
		"拿掉沒有的":   {"A=1", "B", "", "A=1"},
		"重複的只留一個": {"A=1\nB=2\nA=3", "A", "4", "A=4\nB=2"},
	} {
		if got := Set(x.text, x.name, x.value); got != x.want {
			t.Errorf("%s：得到 %q，要的是 %q", name, got, x.want)
		}
	}
}
