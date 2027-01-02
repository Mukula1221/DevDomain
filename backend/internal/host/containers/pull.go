package containers

import (
	"encoding/json"
	"os"
	"slices"
	"strings"

	"devdomain/internal/host/wsl"
)

// Pull 是一個 image 下載到哪裡。
type Pull struct {
	Name  string  `json:"name"`
	Done  int64   `json:"done"`  // 下載了幾個 byte
	Total int64   `json:"total"` // 目前知道的大小，還不知道是 0
	Part  float64 `json:"part"`  // 進度條畫到哪裡，0 到 1
	Ended bool    `json:"ended"`
}

// Pulls 從 compose 印的 JSON 看出每個 image 下載到哪裡。
type Pulls struct {
	all    []*pulling
	failed string // 哪一個 image 失敗、為什麼
}

type pulling struct {
	Pull
	layers map[string]*layer
}

type layer struct{ done, total int64 }

// Watched 讓 compose 用 JSON 印出下載進度。podman-compose 和很舊的 compose 不認得，會照平常的印。
func Watched(engine string, env []string) []string { return with(engine, env, "COMPOSE_PROGRESS=json") }

// offline 不讓 compose 下載檔案裡引用的 git 網址和 OCI image。只是讀內容時用，使用者還沒有按啟動。
// 一定要寫 false：沒有寫的話，compose 會照專案的 .env，那可能是別人寫的。電腦上自己設定過的就照設定的。
func offline(engine string, env []string) []string {
	var off []string
	for _, name := range []string{"COMPOSE_EXPERIMENTAL_GIT_REMOTE", "COMPOSE_EXPERIMENTAL_OCI_REMOTE"} {
		if os.Getenv(name) == "" {
			off = append(off, name+"=false")
		}
	}
	return with(engine, env, off...)
}

// with 多給 compose 幾個環境變數。
func with(engine string, env []string, more ...string) []string {
	env = append(slices.Clone(env), more...)
	if _, distro := wsl.Split(engine); distro != "" { // 寫在 WSLENV 裡的才會帶進 WSL
		var shared []string
		for _, one := range more {
			name, _, _ := strings.Cut(one, "=")
			shared = append(shared, name+"/u")
		}
		if old := os.Getenv("WSLENV"); old != "" {
			shared = append(shared, old)
		}
		env = append(env, "WSLENV="+strings.Join(shared, ":"))
	}
	return env
}

// Unwatchable 是認得 COMPOSE_PROGRESS，但是還不支援 json 的 compose 說的。
func Unwatchable(said string) bool { return strings.HasPrefix(said, "unsupported --progress value") }

// imageMark 是 compose 在 image 名稱前面加的字。
const imageMark = "Image "

// Read 看一行。say 是要寫進 log 的，每一層的進度太多所以不寫。ok 代表這一行是進度，不是別的內容。
func (p *Pulls) Read(line string) (say string, ok bool) {
	if !strings.HasPrefix(line, "{") {
		return "", false
	}
	var x struct {
		ID      string
		Parent  string `json:"parent_id"`
		Status  string
		Text    string
		Details string
		Current int64
		Total   int64
		Message string
	}
	if json.Unmarshal([]byte(line), &x) != nil || x.ID == "" && x.Message == "" {
		return "", false
	}
	if x.Message != "" { // 最後說的原因沒有寫是哪個 image
		first, _, _ := strings.Cut(x.Message, "\n")
		if p.failed != "" {
			first = p.failed
		}
		return first, true
	}
	if name, is := strings.CutPrefix(x.Parent, imageMark); is {
		p.of(name).layer(x.ID, x.Text, x.Current, x.Total)
		return "", true
	}
	if name, is := strings.CutPrefix(x.ID, imageMark); is {
		switch {
		case x.Status == "Error":
			p.failed = name + ": " + x.Details
			return p.failed, true
		case x.Text == "Pulling":
			p.of(name)
		case x.Text == "Pulled":
			one := p.of(name)
			one.Done, one.Part, one.Ended = one.Total, 1, true
		}
	}
	return x.ID + " " + x.Text, true
}

func (p *Pulls) of(name string) *pulling {
	if i := slices.IndexFunc(p.all, func(x *pulling) bool { return x.Name == name }); i >= 0 {
		return p.all[i]
	}
	one := &pulling{Pull: Pull{Name: name}, layers: map[string]*layer{}}
	p.all = append(p.all, one)
	return one
}

func (x *pulling) layer(id, text string, current, total int64) {
	one := x.layers[id]
	if one == nil {
		one = &layer{}
		x.layers[id] = one
	}
	switch text {
	case "Pulling fs layer", "Waiting", "Preparing":
	case "Downloading":
		one.done, one.total = current, max(total, current)
	default: // 下載完了。解壓縮時的數字不是下載了多少
		one.done = one.total
	}
	x.Done, x.Total = 0, 0
	for _, l := range x.layers {
		x.Done, x.Total = x.Done+l.done, x.Total+l.total
	}
	if x.Total > 0 { // 每一層開始下載才知道有多大，總數會變大，進度條不能往回走
		x.Part = max(x.Part, float64(x.Done)/float64(x.Total))
	}
}

// List 是照開始的順序，每個 image 現在怎樣。
func (p *Pulls) List() []Pull {
	out := make([]Pull, len(p.all))
	for i, x := range p.all {
		out[i] = x.Pull
	}
	return out
}
