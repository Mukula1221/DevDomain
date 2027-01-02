package control

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"devdomain/internal/host/containers"
	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

// Options 是 devdomain-host 開在哪些 port、東西放在哪個資料夾。
type Options struct {
	Dir       string // 放設定、token 和記錄的資料夾
	Version   string
	Only      string // 只認這個資料夾底下的專案，給整體測試用，才不會碰到正在用的 server
	Port      int
	HTTPSPort int
	UIPort    int             // 管理畫面，cmd 版沒有，是 0
	Engine    string          // 用 docker 還是 podman，更新自己時要用
	Container string          // container 的名稱
	Engines   []string        // 去哪幾個指令看有哪些 container
	LoginKey  string          // 登入時要執行的寫在登錄檔的哪裡，空白是平常的。測試時換掉
	Linuxes   func() []string // 裝了哪些 WSL，沒有給就自己找。測試時換成假的
	// OnlyContainers 是只認名稱是這些開頭的 container，用逗號隔開。給整體測試用，不碰使用者的
	OnlyContainers string
	Proxy          string // 下載新版時走的 proxy
	Releases       string // 去哪裡下載新版，空白是 GitHub
	Listen         []string
	// Outward 是多開在對外的位址，只接受這台電腦自己連進來的。給一般使用者執行的 podman 用，它的 container 只連得到那裡
	Outward bool
	Lang    lang.Code // 指令的輸出用哪一種語言
	System  lang.Code // 使用者沒有選語言時，右下角的圖示用哪一種
}

// OptionsFromEnv 讀環境變數。沒有指定資料夾時，用執行檔所在的資料夾。
func OptionsFromEnv(version string) (Options, error) {
	o := Options{Version: version, Dir: os.Getenv("DEVDOMAIN_HOST_DIR"), Only: os.Getenv("DEVDOMAIN_HOST_ONLY"), Listen: []string{"127.0.0.1"}, Lang: lang.Console(), System: cmp.Or(lang.FromEnv(), lang.System(), lang.English),
		Engine: cmp.Or(os.Getenv("DEVDOMAIN_ENGINE"), "docker"), Container: cmp.Or(os.Getenv("DEVDOMAIN_NAME"), "devdomain"), Engines: containers.Programs, OnlyContainers: os.Getenv("DEVDOMAIN_HOST_ONLY_CONTAINERS"), Proxy: os.Getenv("DEVDOMAIN_PROXY"), Releases: os.Getenv("DEVDOMAIN_RELEASES")}
	if o.Dir == "" {
		exe, err := os.Executable()
		if err != nil {
			return o, err
		}
		o.Dir = filepath.Dir(exe)
	}
	if v := os.Getenv("DEVDOMAIN_HOST_LISTEN"); v != "" {
		o.Listen = strings.Split(v, ",")
		if i := slices.Index(o.Listen, "self"); i >= 0 {
			o.Listen, o.Outward = slices.Delete(o.Listen, i, i+1), true
		}
	}
	for _, x := range []struct {
		name     string
		fallback int
		into     *int
	}{{"DEVDOMAIN_HOST_PORT", 8901, &o.Port}, {"DEVDOMAIN_HTTPS_PORT", 443, &o.HTTPSPort}, {"DEVDOMAIN_UI_PORT", 0, &o.UIPort}} {
		*x.into = x.fallback
		if v := os.Getenv(x.name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 65535 {
				return o, lang.T("{setting}不是正確的 port", x.name+"="+v)
			}
			*x.into = n
		}
	}
	return o, nil
}

// Chosen 是使用者在管理畫面選的語言，沒有選是空白。腳本也會讀這個檔。
func (o Options) Chosen() lang.Code { return lang.ReadChoice(o.Path("language")) }

// Remember 記住管理畫面選的語言。
func (o Options) Remember(c lang.Code) error {
	if c == NoChoice {
		c = ""
	}
	if c == o.Chosen() || (c != "" && !lang.Valid(c)) {
		return nil
	}
	return filesys.WriteFile(o.Path("language"), []byte(c+"\n"), 0o600)
}

// Path 是資料夾裡某個檔案的位置。
func (o Options) Path(name string) string { return filepath.Join(o.Dir, name) }

// Command 是在這台電腦上執行 devdomain 的寫法，任何資料夾都能用。用斜線是因為 Git Bash 會吃掉反斜線。
func (o Options) Command() string {
	name := "devdomain.sh"
	if runtime.GOOS == "windows" {
		name = "devdomain.cmd"
	}
	file := filepath.Join(filepath.Dir(o.Dir), name)
	if _, err := os.Stat(file); err != nil {
		return "devdomain" // host 放在別的地方，用安裝時加的指令
	}
	if file = filepath.ToSlash(file); strings.Contains(file, " ") {
		return `"` + file + `"`
	}
	return file
}

// ReadToken 讀指令和管理程式要帶的密碼。create 是還沒有的時候自動產生。
func (o Options) ReadToken(create bool) (string, error) {
	b, err := os.ReadFile(o.Path("token"))
	token := strings.TrimSpace(string(b))
	if err == nil && token != "" {
		return token, nil
	}
	if !create || (err != nil && !errors.Is(err, fs.ErrNotExist)) {
		return "", err
	}
	token = rand.Text()
	return token, filesys.WriteFile(o.Path("token"), []byte(token+"\n"), 0o600)
}

// info 記著背景的程式開在哪個 port，指令才找得到。
type info struct {
	Port int `json:"port"`
}

// InfoFile 是記著 port 的檔案，停掉就會刪掉。
func (o Options) InfoFile() string { return o.Path("running.json") }

// WriteInfo 記下現在開在哪個 port。
func (o Options) WriteInfo() error {
	b, err := json.Marshal(info{o.Port})
	if err != nil {
		return err
	}
	return filesys.WriteFile(o.InfoFile(), b, 0o600)
}
