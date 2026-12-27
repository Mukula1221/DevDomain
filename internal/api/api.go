// Package api 是管理畫面用的 HTTP API，也負責送出網頁本身。
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/caddy"
	"devdomain/internal/caddyfile"
	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/hostaddr"
	"devdomain/internal/reply"
	"devdomain/internal/supervisor"
	"devdomain/internal/versions"
)

const maxBody = 4 << 20

// Server 提供管理畫面。Token 用來認出自己，偵測本機位址時會用到。
type Server struct {
	Engine     *engine.Engine
	Supervisor *supervisor.Supervisor
	Version    string
	Token      string
	UI         fs.FS

	// Detect 重新偵測連回使用者電腦的位址，由主程式提供。
	Detect func(ctx context.Context) error

	reach    reachCache
	update   updateJob
	hostSeen atomic.Bool // 上次問的時候，devdomain-host 有沒有開著
	prefs    sync.Mutex  // 一次只改一個偏好，不然後面的會蓋掉前面的
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+hostaddr.PingPath, hostaddr.PingHandler(s.Token))

	handle := func(pattern string, h func(w http.ResponseWriter, r *http.Request) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, maxBody)
			if err := h(w, r); err != nil {
				writeError(w, err)
			}
		})
	}
	handle("GET /api/state", s.getState)
	handle("POST /api/service/{action}", s.service)
	handle("POST /api/sites", s.createSite)
	handle("PUT /api/sites/{id}", s.updateSite)
	handle("DELETE /api/sites/{id}", s.deleteSite)
	handle("POST /api/sites/{id}/{action}", s.siteAction)
	handle("POST /api/preview", s.preview)
	handle("PUT /api/settings", s.saveSettings)
	handle("POST /api/reset", s.reset)
	handle("GET /api/caddyfile", s.getCaddyfile)
	handle("GET /api/history", s.getHistory)
	handle("POST /api/history/{id}/restore", s.restore)
	handle("GET /api/logs", s.getLogs)
	handle("DELETE /api/logs", s.clearLogs)
	handle("GET /api/messages", s.getMessages)
	handle("GET /api/cert/root.crt", s.getRootCert)
	handle("GET /api/folders", s.getFolders)
	handle("GET /api/export", s.export)
	handle("POST /api/import", s.importConfig)
	handle("POST /api/host/detect", s.detectHost)
	handle("POST /api/update/{action}", s.updateAction)
	handle("DELETE /api/notice", s.clearNotice)
	handle("PATCH /api/preferences", s.changePreferences)
	handle("/api/host/{action...}", s.hostAction)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, reply.Because(http.StatusNotFound, "沒有這個功能"))
	})
	mux.Handle("/mcp", s.assistant())
	mux.Handle("/", s.static())

	// 擋掉別的網站偷偷送來的請求：先看 Host 是不是本機，再看請求是不是自己的頁面送的。
	return secure(onlyLocalHost(http.NewCrossOriginProtection().Handler(mux)))
}

func onlyLocalHost(next http.Handler) http.Handler {
	allowed := []string{"localhost", "127.0.0.1", "::1", config.ReservedDomain}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if !slices.Contains(allowed, strings.Trim(strings.ToLower(host), "[]")) {
			writeError(w, reply.Because(http.StatusForbidden, "管理畫面只能從 localhost 打開"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func secure(next http.Handler) http.Handler {
	// connect-src 要放行，畫面才能檢查憑證和開發 server 有沒有開。
	const policy = "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; connect-src 'self' http: https:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", policy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) static() http.Handler {
	files := http.FileServerFS(s.UI)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable") // 檔名有雜湊，內容不會變
		} else {
			w.Header().Set("Cache-Control", "no-cache")
			if _, err := fs.Stat(s.UI, name); name == "" || err != nil {
				s.index(w, r) // 畫面自己處理網址，例如 /logs
				return
			}
		}
		files.ServeHTTP(w, r)
	})
}

// index 送出網頁時就寫好顏色，畫面才不會先閃一下別的顏色。
func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	page, err := fs.ReadFile(s.UI, "index.html")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	p := s.preferences()
	view, err := json.Marshal(p.View)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	page = bytes.Replace(page, []byte("<html"), fmt.Appendf(nil, `<html data-mode="%s" data-color="%s" data-view="%s"`, p.Mode, p.Color, html.EscapeString(string(view))), 1)
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(page))
}

func writeError(w http.ResponseWriter, err error) {
	status, body, known := reply.Fail(err)
	if !known {
		switch {
		case errors.Is(err, engine.ErrStale):
			status, body.Code = http.StatusConflict, "stale"
		case errors.Is(err, engine.ErrGone), errors.Is(err, config.ErrNoEntry):
			status, body.Code = http.StatusNotFound, "gone"
		case errors.Is(err, config.ErrBroken):
			body.Code = "broken"
		case errors.Is(err, caddy.ErrDown):
			status, body = http.StatusServiceUnavailable, reply.Error{Code: "down", Message: "Caddy 還沒啟動完成，等一下再試"}
		}
	}
	reply.JSON(w, status, body)
}

func ok(w http.ResponseWriter) error {
	reply.JSON(w, http.StatusOK, struct{}{})
	return nil
}

type stateBody struct {
	App      appInfo           `json:"app"`
	Service  supervisor.Status `json:"service"`
	Caddy    versions.Status   `json:"caddy"`
	Update   *updateState      `json:"update"`
	Cert     *engine.CertInfo  `json:"cert"`
	Config   *config.Config    `json:"config"`
	Reach    map[string]string `json:"reach"`
	Error    *reply.Error      `json:"error"` // 設定檔讀不出來時才有
	Defaults defaults          `json:"defaults"`
	Host     hostView          `json:"host"`
	Prefs    Preferences       `json:"preferences"`
}

type appInfo struct {
	Version      string `json:"version"`
	HTTPPort     int    `json:"httpPort"`
	HTTPSPort    int    `json:"httpsPort"`
	UIPort       int    `json:"uiPort"`
	HostAddress  string `json:"hostAddress"`
	HostDetected bool   `json:"hostDetected"`
	ListenHint   string `json:"listenHint"`
	TrustURL     string `json:"trustUrl"`
}

// defaults 讓畫面的「還原預設值」和新增表單，跟後端用同一份預設值。
type defaults struct {
	Site     config.Site     `json:"site"`
	Settings config.Settings `json:"settings"`
}

func (s *Server) getState(w http.ResponseWriter, r *http.Request) error {
	body := stateBody{
		Service: s.Supervisor.Status(), Caddy: s.Engine.Versions.Status(), Update: s.update.get(),
		App:      appInfo{Version: s.Version, HTTPPort: s.Engine.HTTPPort, HTTPSPort: s.Engine.HTTPSPort, UIPort: s.Engine.UIPort, TrustURL: s.trustURL()},
		Defaults: defaults{config.NewSite(), config.DefaultSettings()},
		Reach:    map[string]string{}, Prefs: s.preferences(),
	}
	if info, err := s.Engine.CertInfo(); err == nil {
		body.Cert = &info
	}
	c, err := s.Engine.Store.Load()
	if err != nil {
		body.Error = &reply.Error{Code: "failed", Message: err.Error()}
		if errors.Is(err, config.ErrBroken) {
			body.Error.Code = "broken"
		}
	} else {
		body.Config = &c
		body.App.HostAddress, body.App.HostDetected = s.Engine.HostAddress(c.Settings)
		body.App.ListenHint = hostaddr.ListenHint(body.App.HostDetected)
		body.Reach = s.reach.get(s.Engine, c)
		body.Host = s.hostState(r.Context(), c.Settings)
	}
	reply.JSON(w, http.StatusOK, body)
	return nil
}

func (s *Server) trustURL() string {
	host := config.ReservedDomain
	if s.Engine.HTTPSPort != 443 {
		host += ":" + strconv.Itoa(s.Engine.HTTPSPort)
	}
	return "https://" + host + caddyfile.TrustPath
}

// reachCache 先回上次的結果，背景再重新檢查。目標沒回應時要等逾時，不能讓畫面跟著卡住。
type reachCache struct {
	mu      sync.Mutex
	at      time.Time
	busy    bool
	results map[string]string
}

const reachTTL = 4 * time.Second

func (r *reachCache) get(e *engine.Engine, c config.Config) map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.busy && time.Since(r.at) > reachTTL {
		r.busy = true
		go func() {
			found := e.Reach(context.Background(), c)
			r.mu.Lock()
			defer r.mu.Unlock()
			r.results, r.at, r.busy = found, time.Now(), false
		}()
	}
	if r.results == nil {
		return map[string]string{}
	}
	return r.results
}

// expire 讓下一次查詢重新檢查，用在改了網域之後。
func (r *reachCache) expire() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.at = time.Time{}
}

func (s *Server) service(w http.ResponseWriter, r *http.Request) error {
	var err error
	switch r.PathValue("action") {
	case "start":
		err = s.Engine.PauseAll(r.Context(), false)
	case "pause":
		err = s.Engine.PauseAll(r.Context(), true)
	case "restart":
		before := s.Supervisor.Starts()
		if err = s.Engine.Restart(r.Context()); err == nil {
			ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
			defer cancel()
			err = s.Supervisor.WaitStarted(ctx, before)
		}
	default:
		return reply.Because(http.StatusNotFound, "沒有這個動作")
	}
	if err != nil {
		return err
	}
	return ok(w)
}

type siteBody struct {
	Site     config.Site `json:"site"`
	Password string      `json:"password"`
	Position *int        `json:"position"`
}

func (b siteBody) input() engine.SiteInput {
	return engine.SiteInput{Site: b.Site, Password: b.Password, Position: b.Position}
}

func (s *Server) createSite(w http.ResponseWriter, r *http.Request) error {
	var b siteBody
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	b.Site.ID = ""
	return s.saveSite(w, r, b)
}

func (s *Server) updateSite(w http.ResponseWriter, r *http.Request) error {
	var b siteBody
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	b.Site.ID = r.PathValue("id")
	return s.saveSite(w, r, b)
}

func (s *Server) saveSite(w http.ResponseWriter, r *http.Request, b siteBody) error {
	saved, err := s.Engine.SaveSite(r.Context(), b.input())
	if err != nil {
		return err
	}
	s.reach.expire()
	reply.JSON(w, http.StatusOK, saved)
	return nil
}

func (s *Server) deleteSite(w http.ResponseWriter, r *http.Request) error {
	if err := s.Engine.DeleteSite(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	return ok(w)
}

func (s *Server) siteAction(w http.ResponseWriter, r *http.Request) error {
	action := r.PathValue("action")
	if action != "start" && action != "pause" {
		return reply.Because(http.StatusNotFound, "沒有這個動作")
	}
	if err := s.Engine.PauseSite(r.Context(), r.PathValue("id"), action == "pause"); err != nil {
		return err
	}
	return ok(w)
}

func (s *Server) preview(w http.ResponseWriter, r *http.Request) error {
	var b siteBody
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	c, err := s.Engine.Store.Load()
	if err != nil {
		return err
	}
	text := s.Engine.PreviewSite(c, b.Site)
	reply.JSON(w, http.StatusOK, map[string]string{"caddyfile": text})
	return nil
}

func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request) error {
	settings := config.DefaultSettings()
	if err := reply.Read(r, &settings); err != nil {
		return err
	}
	if err := s.Engine.SaveSettings(r.Context(), settings); err != nil {
		return err
	}
	s.reach.expire()
	return ok(w)
}

func (s *Server) reset(w http.ResponseWriter, r *http.Request) error {
	var b struct{ All bool }
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	act := s.Engine.ResetSettings
	if b.All {
		act = s.Engine.ResetAll
	}
	if err := act(r.Context()); err != nil {
		return err
	}
	return ok(w)
}

func (s *Server) getCaddyfile(w http.ResponseWriter, _ *http.Request) error {
	c, err := s.Engine.Store.Load()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, s.Engine.Render(c).Text)
	return nil
}

func (s *Server) getHistory(w http.ResponseWriter, _ *http.Request) error {
	h, err := s.Engine.Store.History()
	if err != nil {
		return err
	}
	reply.JSON(w, http.StatusOK, h)
	return nil
}

func (s *Server) restore(w http.ResponseWriter, r *http.Request) error {
	if err := s.Engine.Restore(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	s.reach.expire()
	return ok(w)
}

func logLimit(r *http.Request) int {
	n, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || n < 1 || n > 2000 {
		return 500
	}
	return n
}

func (s *Server) accessLog() string  { return filepath.Join(s.Engine.LogDir(), "access.log") }
func (s *Server) runtimeLog() string { return filepath.Join(s.Engine.LogDir(), "caddy.log") }

func (s *Server) getLogs(w http.ResponseWriter, r *http.Request) error {
	entries, next, err := accesslog.Requests(s.accessLog(), r.URL.Query().Get("after"), logLimit(r))
	if err != nil {
		return err
	}
	reply.JSON(w, http.StatusOK, map[string]any{"entries": entries, "next": next})
	return nil
}

func (s *Server) getMessages(w http.ResponseWriter, r *http.Request) error {
	entries, next, err := accesslog.Messages(s.runtimeLog(), r.URL.Query().Get("after"), logLimit(r))
	if err != nil {
		return err
	}
	reply.JSON(w, http.StatusOK, map[string]any{"entries": entries, "next": next})
	return nil
}

func (s *Server) clearLogs(w http.ResponseWriter, _ *http.Request) error {
	if err := errors.Join(accesslog.Clear(s.accessLog()), accesslog.Clear(s.runtimeLog())); err != nil {
		return err
	}
	return ok(w)
}

func (s *Server) getRootCert(w http.ResponseWriter, _ *http.Request) error {
	b, err := s.Engine.RootCert()
	if err != nil {
		return reply.Because(http.StatusServiceUnavailable, err.Error())
	}
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", `attachment; filename="devdomain-root.crt"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
	return nil
}

// getFolders 列出 sites 裡面的資料夾，給「資料夾網站」選。最多往下看三層。
func (s *Server) getFolders(w http.ResponseWriter, _ *http.Request) error {
	folders := []string{}
	root := os.DirFS(s.Engine.SitesDir)
	err := fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == "." && errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll // 沒有掛資料夾進來
			}
			return err
		}
		if !d.IsDir() || path == "." {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" || strings.Count(path, "/") > 2 || len(folders) >= 500 {
			return fs.SkipDir
		}
		folders = append(folders, path)
		return nil
	})
	if err != nil {
		return fmt.Errorf("讀不到 sites 資料夾：%w", err)
	}
	reply.JSON(w, http.StatusOK, folders)
	return nil
}

func (s *Server) export(w http.ResponseWriter, _ *http.Request) error {
	c, err := s.Engine.Store.Load()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="devdomain-%s.json"`, time.Now().Format("20060102-1504")))
	reply.JSON(w, http.StatusOK, c.Shared())
	return nil
}

func (s *Server) importConfig(w http.ResponseWriter, r *http.Request) error {
	c, err := DecodeConfig(r.Body)
	if err != nil {
		return reply.Because(http.StatusBadRequest, err.Error())
	}
	waiting, err := s.Engine.Import(r.Context(), c)
	if err != nil {
		return err
	}
	s.reach.expire()
	reply.JSON(w, http.StatusOK, map[string][]string{"waiting": waiting})
	return nil
}

// DecodeConfig 讀匯出檔。隨便一個 JSON 檔都會被讀成空的設定，所以要先確認是不是 DevDomain 匯出的。
func DecodeConfig(r io.Reader) (config.Config, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return config.Config{}, err
	}
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")) // 記事本和舊版 PowerShell 會在開頭加上 BOM
	var shape struct {
		Schema int             `json:"schema"`
		Sites  json.RawMessage `json:"sites"`
	}
	if err := json.Unmarshal(b, &shape); err != nil || shape.Schema < 1 || shape.Sites == nil {
		return config.Config{}, errors.New("這不是 DevDomain 匯出的設定檔")
	}
	if shape.Schema > config.SchemaVersion {
		return config.Config{}, errors.New("這份設定檔是比較新的 DevDomain 匯出的，請先更新 DevDomain")
	}
	var c config.Config
	if err := json.Unmarshal(b, &c); err != nil {
		return config.Config{}, fmt.Errorf("設定檔的內容不對：%w", err)
	}
	return c, nil
}

func (s *Server) detectHost(w http.ResponseWriter, r *http.Request) error {
	if s.Detect == nil {
		return reply.Because(http.StatusNotImplemented, "這裡不能偵測")
	}
	if err := s.Detect(r.Context()); err != nil {
		return err
	}
	s.reach.expire()
	return ok(w)
}

func (s *Server) clearNotice(w http.ResponseWriter, _ *http.Request) error {
	s.Supervisor.ClearNotice()
	s.update.clear()
	return ok(w)
}
