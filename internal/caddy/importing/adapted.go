package importing

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/caddy/command"
	"devdomain/internal/config"
	"devdomain/lang"
)

// Adapt 請 Caddy 把 Caddyfile 換成 JSON。
type Adapt func(ctx context.Context, text string) (string, error)

// 下面是 Caddy 的 JSON 裡用得到的部分。

type route struct {
	Match  []map[string]json.RawMessage `json:"match"`
	Handle []handler                    `json:"handle"`
}

type handler struct {
	Handler string  `json:"handler"`
	Routes  []route `json:"routes"`

	Upstreams []struct{ Dial string } `json:"upstreams"`
	Transport struct {
		Protocol string
		Root     string
		Versions []string
		TLS      *struct {
			Insecure bool `json:"insecure_skip_verify"`
		}
		Dial        time.Duration `json:"dial_timeout"`
		Response    time.Duration `json:"response_header_timeout"`
		FastCGIRead time.Duration `json:"read_timeout"`
	} `json:"transport"`
	Balancing struct {
		Policy struct {
			Policy  string
			Weights []int
			Field   string // header
			Key     string // query
			Name    string // cookie
		} `json:"selection_policy"`
		Wait time.Duration `json:"try_duration"`
	} `json:"load_balancing"`
	Health struct {
		Active struct {
			URI      string
			Interval time.Duration
			Timeout  time.Duration
			Status   int `json:"expect_status"`
		}
		Passive struct {
			Duration time.Duration `json:"fail_duration"`
			Fails    int           `json:"max_fails"`
			Status   []int         `json:"unhealthy_status"`
		}
	} `json:"health_checks"`
	Headers json.RawMessage `json:"headers"` // reverse_proxy 是要改哪些標頭，static_response 是標頭的內容

	Root   string    `json:"root"`
	Browse *struct{} `json:"browse"`

	URI   string `json:"uri"`
	Strip string `json:"strip_path_prefix"`

	Body   string `json:"body"`
	Status any    `json:"status_code"`

	Request  *headerOps `json:"request"`
	Response *headerOps `json:"response"`

	MaxSize int64 `json:"max_size"`

	Providers struct {
		Basic struct {
			Accounts []struct{ Username, Password string }
			Hash     struct{ Algorithm string }
		} `json:"http_basic"`
	} `json:"providers"`
}

type headerOps struct {
	Set     map[string][]string `json:"set"`
	Add     map[string][]string `json:"add"`
	Delete  []string            `json:"delete"`
	Replace json.RawMessage     `json:"replace"`
	Require json.RawMessage     `json:"require"`
}

// rules 換成我們的寫法，照名稱排。有換不過來的就回傳 false。
func (h *headerOps) rules() (out []config.HeaderRule, ok bool) {
	if h == nil {
		return nil, true
	}
	for op, list := range map[string]map[string][]string{"set": h.Set, "add": h.Add} {
		for name, values := range list {
			for i, v := range values {
				if i > 0 {
					op = "add"
				}
				out = append(out, config.HeaderRule{Op: op, Name: name, Value: v})
			}
		}
	}
	for _, name := range h.Delete {
		if strings.Contains(name, "*") {
			return nil, false
		}
		out = append(out, config.HeaderRule{Op: "remove", Name: name})
	}
	slices.SortStableFunc(out, func(a, b config.HeaderRule) int { return strings.Compare(a.Name, b.Name) })
	return out, h.Replace == nil && h.Require == nil
}

func (h handler) status(usual int) int {
	switch s := h.Status.(type) {
	case float64:
		return int(s)
	case string:
		if n, err := strconv.Atoi(s); err == nil {
			return n
		}
	}
	return usual
}

// location 是轉址要轉去哪裡，不是轉址回傳空的。
func (h handler) location() string {
	var headers map[string][]string
	if h.Handler != "static_response" || json.Unmarshal(h.Headers, &headers) != nil || len(headers["Location"]) == 0 {
		return ""
	}
	return headers["Location"][0]
}

// flat 是裡面全部的 route，不分層。
func flat(routes []route) (out []route) {
	for _, r := range routes {
		out = append(out, r)
		for _, h := range r.Handle {
			out = append(out, flat(h.Routes)...)
		}
	}
	return out
}

// asked 是一條要問 Caddy 的指令，和它的答案。
type asked struct {
	text   string
	routes []route
	err    error
}

// whereRE 是訊息裡的行數。那是問的時候的，不是使用者檔案的。
var whereRE = regexp.MustCompile(`-:\d+:\s*|,? at -:\d+`)

// ask 一次問全部。每一條放在自己的網域裡，答案才分得開。
func ask(ctx context.Context, adapt Adapt, all []*asked) error {
	err := askSome(ctx, adapt, all)
	var refused *command.ConfigError
	if err == nil || !errors.As(err, &refused) {
		return err
	}
	if len(all) == 1 {
		all[0].err = lang.T("Caddy 說：{why}", whereRE.ReplaceAllString(refused.Message, ""))
		return nil
	}
	half := len(all) / 2 // 有一條 Caddy 不認得，全部都不會有答案。對半分開問，才知道是哪一條
	if err := ask(ctx, adapt, all[:half]); err != nil {
		return err
	}
	return ask(ctx, adapt, all[half:])
}

func askSome(ctx context.Context, adapt Adapt, all []*asked) error {
	if len(all) == 0 {
		return nil
	}
	var b strings.Builder
	for i, a := range all {
		fmt.Fprintf(&b, "http://d%d.invalid {\n%s\n}\n", i, a.text)
	}
	out, err := adapt(ctx, b.String())
	if err != nil {
		return err
	}
	var got struct {
		Apps struct {
			HTTP struct {
				Servers map[string]struct{ Routes []route }
			}
		}
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		return err
	}
	for _, s := range got.Apps.HTTP.Servers {
		for _, r := range s.Routes {
			for _, m := range r.Match {
				var hosts []string
				if json.Unmarshal(m["host"], &hosts) != nil || len(hosts) != 1 {
					continue
				}
				i, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(hosts[0], "d"), ".invalid"))
				if err != nil || i < 0 || i >= len(all) {
					continue
				}
				for _, h := range r.Handle {
					all[i].routes = append(all[i].routes, h.Routes...)
				}
			}
		}
	}
	return nil
}

// place 是符合條件的路徑。
type place struct {
	path  string
	exact bool
}

// matched 看懂條件。whole 是沒有條件。換不過來的 ok 是 false。
func matched(sets []map[string]json.RawMessage) (places []place, when []config.Condition, whole, ok bool) {
	when = []config.Condition{}
	if len(sets) == 0 {
		return nil, when, true, true
	}
	if len(sets) > 1 {
		return nil, nil, false, false
	}
	for kind, raw := range sets[0] {
		switch kind {
		case "path":
			var paths []string
			if json.Unmarshal(raw, &paths) != nil {
				return nil, nil, false, false
			}
			for _, p := range paths {
				rest, wild := strings.CutSuffix(p, "*")
				if strings.Contains(rest, "*") || !strings.HasPrefix(rest, "/") {
					return nil, nil, false, false
				}
				at := place{strings.TrimSuffix(rest, "/"), !wild}
				if at.path == "" {
					at.path = "/"
				}
				if i := slices.IndexFunc(places, func(x place) bool { return x.path == at.path }); i >= 0 { // /api 和 /api/* 一起寫，就是我們的 /api
					places[i].exact = places[i].exact && at.exact
					continue
				}
				places = append(places, at)
			}
		case "method":
			var methods []string
			if json.Unmarshal(raw, &methods) != nil {
				return nil, nil, false, false
			}
			when = append(when, config.Condition{Kind: config.KindMethod, Op: config.OpIs, Value: strings.Join(methods, " ")})
		case config.KindHeader, config.KindQuery:
			var fields map[string][]string
			if json.Unmarshal(raw, &fields) != nil {
				return nil, nil, false, false
			}
			for name, values := range fields {
				c := config.Condition{Kind: kind, Name: name, Op: config.OpMissing}
				if len(values) > 1 {
					return nil, nil, false, false
				}
				if len(values) == 1 {
					v := values[0]
					switch inner := strings.Trim(v, "*"); {
					case v == "*":
						c.Op = config.OpExists
					case strings.Contains(inner, "*"):
						return nil, nil, false, false
					case inner == v:
						c.Op, c.Value = config.OpIs, v
					case "*"+inner+"*" == v:
						c.Op, c.Value = config.OpHas, inner
					default:
						return nil, nil, false, false
					}
				}
				when = append(when, c)
			}
		default:
			return nil, nil, false, false
		}
	}
	slices.SortFunc(when, func(a, b config.Condition) int { return strings.Compare(a.Kind+a.Name, b.Kind+b.Name) })
	return places, when, false, true
}

// account 是 basic_auth 的帳號。只有一個、用 bcrypt 的才放得進我們的設定。
func (h handler) account() (name, hash string, ok bool) {
	all := h.Providers.Basic.Accounts
	if len(all) != 1 || h.Providers.Basic.Hash.Algorithm != "bcrypt" {
		return "", "", false
	}
	hash = all[0].Password
	if !strings.HasPrefix(hash, "$2") { // 舊版的 Caddy 會再用 base64 包一次
		b, err := base64.StdEncoding.DecodeString(hash)
		if err != nil {
			return "", "", false
		}
		hash = string(b)
	}
	return all[0].Username, hash, true
}

func size(n int64) string {
	for _, u := range []struct {
		name string
		size int64
	}{{"GiB", 1 << 30}, {"GB", 1e9}, {"MiB", 1 << 20}, {"MB", 1e6}, {"KiB", 1 << 10}, {"KB", 1e3}} {
		if n%u.size == 0 {
			return strconv.FormatInt(n/u.size, 10) + u.name
		}
	}
	return strconv.FormatInt(n, 10) + "B"
}

// span 寫成 10s、1m30s 這樣，不留後面的 0。
func span(d time.Duration) string {
	text := d.String()
	if strings.HasSuffix(text, "m0s") {
		text = strings.TrimSuffix(text, "0s")
	}
	if strings.HasSuffix(text, "h0m") {
		text = strings.TrimSuffix(text, "0m")
	}
	return text
}
