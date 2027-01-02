// Package api 是管理畫面用的 HTTP API，也負責送出網頁本身。
package api

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"sync"
	"sync/atomic"

	"devdomain/internal/assistant"
	"devdomain/internal/caddy"
	"devdomain/internal/caddy/supervisor"
	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/events"
	"devdomain/internal/filter"
	"devdomain/internal/hostaddr"
	"devdomain/internal/mask"
	"devdomain/internal/reply"
	"devdomain/lang"
)

const maxBody = 4 << 20

// Server 提供管理畫面。Token 用來認出自己，偵測本機位址時會用到。
type Server struct {
	Engine     *engine.Engine
	Supervisor *supervisor.Supervisor
	Filter     *filter.Filter
	Version    string
	Token      string
	UI         fs.FS

	// Detect 重新偵測連回使用者電腦的位址，由主程式提供。
	Detect func(ctx context.Context) error

	reach    reachCache
	update   updateJob
	bench    benchJob
	hostSeen atomic.Bool // 上次問的時候，devdomain-host 有沒有開著
	prefs    sync.Mutex  // 一次只改一個偏好，不然後面的會蓋掉前面的
	exports  sync.Map    // 正在匯出的讀到哪裡，用 ticket 找
	routes   []string    // 要登入的，測試會一個一個試
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+hostaddr.PingPath, hostaddr.PingHandler(s.Token))

	plain := func(h func(w http.ResponseWriter, r *http.Request) error) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, maxBody)
			r = r.WithContext(events.With(r.Context(), events.Web))
			if err := h(w, r); err != nil {
				s.writeError(w, r, err)
			}
		})
	}
	// 設了密碼之後，每一個都要登入。不用登入的要明確寫在 open，或加上還有誰可以用
	also := map[string]func(r *http.Request) bool{"GET /api/state": s.byHost, "GET /metrics": s.byProgram}
	handle := func(pattern string, h func(w http.ResponseWriter, r *http.Request) error) {
		s.routes = append(s.routes, pattern)
		mux.Handle(pattern, s.signIn(plain(h), also[pattern]))
	}
	open := func(pattern string, h func(w http.ResponseWriter, r *http.Request) error) {
		mux.Handle(pattern, plain(h))
	}
	open("POST /api/login", s.enter)
	open("DELETE /api/login", s.leave)
	open("GET /api/cert/root.crt", s.getRootCert) // 公開的憑證，沒有私鑰
	open("GET /connect.ps1", s.connect("install.ps1", "$version = ''", "$version = '{version}'"))
	open("GET /connect.sh", s.connect("install.sh", "version= #", "version={version} #"))
	handle("PUT /api/password", s.changePassword)
	handle("POST /api/token", s.newToken)
	handle("DELETE /api/token", s.dropToken)
	handle("GET /api/state", s.getState)
	handle("POST /api/service/{action}", s.service)
	handle("POST /api/sites", s.createSite)
	handle("PUT /api/sites/{id}", s.updateSite)
	handle("DELETE /api/sites/{id}", s.deleteSite)
	handle("POST /api/sites/{id}/{action}", s.siteAction)
	handle("PUT /api/sites/order", s.reorder)
	handle("POST /api/preview", s.preview)
	handle("POST /api/check/{what}", s.checkInput)
	handle("PUT /api/settings", s.saveSettings)
	handle("POST /api/alerts/test", s.testAlert)
	handle("GET /api/bench", s.getBench)
	handle("POST /api/bench", s.startBench)
	handle("POST /api/bench/stop", s.stopBench)
	handle("DELETE /api/bench/{id}", s.removeBench)
	handle("POST /api/reset", s.reset)
	handle("GET /api/caddyfile", s.getCaddyfile)
	handle("GET /api/history", s.getHistory)
	handle("GET /api/history/{id}", s.getEntry)
	handle("POST /api/history/{id}/restore", s.restore)
	s.records(handle)
	s.captures(handle)
	s.storages(handle)
	handle("GET /api/sites/{id}/cache", s.getCache)
	handle("DELETE /api/sites/{id}/cache", s.clearCache)
	handle("GET /api/folders", s.getFolders)
	handle("GET /api/export", s.export)
	handle("POST /api/import", s.importConfig)
	handle("POST /api/import/read", s.readForeign)
	handle("POST /api/host/detect", s.detectHost)
	handle("POST /api/update/{action}", s.updateAction)
	handle("POST /api/release/{action}", s.releaseAction)
	handle("DELETE /api/notice", s.clearNotice)
	handle("PATCH /api/preferences", s.changePreferences)
	handle("POST /api/share", s.share)
	handle("POST /api/certs", s.addCert)
	handle("POST /api/certs/issue", s.issueCert)
	handle("/api/host/{action...}", s.hostAction)
	s.edgeRoutes(handle)
	s.mailRoutes(handle)
	handle("/api/", func(http.ResponseWriter, *http.Request) error {
		return reply.Because(http.StatusNotFound, lang.T("不支援這個功能"))
	})
	mux.Handle("/mcp", s.signIn(assistant.New(s.Engine, s.Filter, s.Version), s.byProgram))
	mux.Handle("/", s.static())

	// 擋掉別的網站偷偷送來的請求：先看 Host 是不是本機，再看請求是不是自己的頁面送的。
	return secure(s.onlyLocalHost(http.NewCrossOriginProtection().Handler(mux)))
}

// speaks 是回答要用的語言：使用者在「外觀和語言」選的，再來是瀏覽器的。
func (s *Server) speaks(r *http.Request) lang.Code {
	return cmp.Or(s.Engine.Chosen(), lang.FromHeader(r.Header.Get("Accept-Language")), s.Engine.Lang, lang.Source)
}

func (s *Server) writeError(w http.ResponseWriter, r *http.Request, err error) {
	status, body, known := reply.Fail(err)
	if !known {
		switch {
		case errors.Is(err, engine.ErrStale):
			status, body.Code = http.StatusConflict, "stale"
		case errors.Is(err, engine.ErrForwardStale):
			status, body.Code = http.StatusConflict, "stale-forward"
		case errors.Is(err, engine.ErrGone), errors.Is(err, engine.ErrNoForward), errors.Is(err, config.ErrNoEntry):
			status, body.Code = http.StatusNotFound, "gone"
		case errors.Is(err, config.ErrBroken):
			body.Code = "broken"
		case errors.Is(err, caddy.ErrDown):
			status, body = http.StatusServiceUnavailable, *reply.New("down", "", lang.T("Caddy 尚未啟動完成，請稍後再試"))
		}
	}
	if status == http.StatusInternalServerError {
		log.Printf("%s %s: %s", r.Method, r.URL.Path, mask.Text(lang.Say(lang.Console(), err)))
	}
	reply.JSON(w, status, body.Said(s.speaks(r)))
}

func ok(w http.ResponseWriter) error {
	reply.JSON(w, http.StatusOK, struct{}{})
	return nil
}
