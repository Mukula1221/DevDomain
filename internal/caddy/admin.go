package caddy

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"devdomain/internal/caddy/command"
	"devdomain/lang"
)

// ErrDown 代表 Caddy 沒有在跑。
var ErrDown = lang.T("Caddy 沒有在執行")

// admin 透過 container 內部的 socket 控制正在跑的 Caddy。
type admin struct{ http *http.Client }

func newAdmin(socket string) *admin {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "unix", socket)
	}
	return &admin{http: &http.Client{Transport: &http.Transport{DialContext: dial, DisableKeepAlives: true}}}
}

func (a *admin) send(ctx context.Context, method, path, contentType, body string) error {
	_, err := a.ask(ctx, method, path, contentType, body)
	return err
}

func (a *admin) get(ctx context.Context, path string) (string, error) {
	return a.ask(ctx, http.MethodGet, path, "", "")
}

func (a *admin) ask(ctx context.Context, method, path, contentType, body string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://localhost"+path, strings.NewReader(body))
	if err != nil {
		return "", err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := a.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", lang.T("{what}（{why}）", ErrDown, err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if res.StatusCode < 300 {
		return string(b), nil
	}
	var reply struct{ Error string }
	if json.Unmarshal(b, &reply) != nil || reply.Error == "" {
		reply.Error = strings.TrimSpace(string(b))
	}
	return "", &command.ConfigError{Message: reply.Error}
}

// load 套用新的設定。Caddy 不接受時會繼續用原本的，不會中斷。
func (a *admin) load(ctx context.Context, caddyfile string) error {
	return a.send(ctx, http.MethodPost, "/load", "text/caddyfile", caddyfile)
}

// stop 讓 Caddy 正常結束。
func (a *admin) stop(ctx context.Context) error {
	return a.send(ctx, http.MethodPost, "/stop", "", "")
}

// running 看 Caddy 有沒有回應。
func (a *admin) running(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return a.send(ctx, http.MethodGet, "/config/admin", "", "") == nil
}
