package api

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"devdomain/internal/caddy"
	"devdomain/internal/caddy/supervisor"
	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/hostaddr"
	"devdomain/internal/release"
	"devdomain/internal/reply"
	"github.com/Mukula1221/Gokula/filesys"
)

type stateBody struct {
	App      appInfo             `json:"app"`
	Service  supervisor.Status   `json:"service"`
	Caddy    caddy.VersionStatus `json:"caddy"`
	Update   *updateState        `json:"update"`
	Release  release.Status      `json:"release"` // DevDomain 自己的
	Cert     *engine.CertInfo    `json:"cert"`
	Config   *config.Config      `json:"config"`
	Reach    map[string]string   `json:"reach"`
	Targets  targetStates        `json:"targets"`
	Error    *reply.Error        `json:"error"` // 設定檔讀不出來時才有
	Defaults defaults            `json:"defaults"`
	Host     hostView            `json:"host"`
	Edge     edgeView            `json:"edge"`
	Prefs    Preferences         `json:"preferences"`
	Watching map[string]watched  `json:"watching"` // 正在記錄完整內容的網域和專案
	Login    loginView           `json:"login"`
	Disk     filesys.Disk        `json:"disk"` // 放 container 資料的磁碟

	Certs map[string]engine.OwnCert `json:"certs"` // 使用者自己的憑證，用編號找。私鑰不在裡面
}

// targetStates 是每個目標現在怎樣，用網域的編號和目標找。只有好幾個目標的才有。
type targetStates map[string]map[string]caddy.Target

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
	Forward  config.Forward  `json:"forward"`
}

func (s *Server) getState(w http.ResponseWriter, r *http.Request) error {
	c := s.speaks(r)
	body := stateBody{
		Service: s.Supervisor.Status().Said(c), Caddy: s.Engine.Caddy.Versions.Status().Said(c), Update: s.update.get().said(c), Release: s.Engine.Release.Status().Said(c),
		App:      appInfo{Version: s.Version, HTTPPort: s.Engine.HTTPPort, HTTPSPort: s.Engine.HTTPSPort, UIPort: s.Engine.UIPort, TrustURL: s.trustURL()},
		Defaults: defaults{config.NewSite(), config.DefaultSettings(), config.NewForward()},
		Reach:    map[string]string{}, Targets: targetStates{}, Prefs: s.preferences(), Watching: s.watching(), Login: s.loginView(), Disk: s.Engine.Disk(), Certs: map[string]engine.OwnCert{},
	}
	if info, err := s.Engine.CertInfo(); err == nil {
		body.Cert = &info
	}
	saved, err := s.Engine.Store.Load()
	if err != nil {
		code := "failed"
		if errors.Is(err, config.ErrBroken) {
			code = "broken"
		}
		said := reply.New(code, "", err).Said(c)
		body.Error = &said
	} else {
		shown := saved
		shown.Settings = saved.Settings.Masked()
		body.Config, body.Certs = &shown, s.Engine.OwnCerts(saved)
		body.App.HostAddress, body.App.HostDetected = s.Engine.HostAddress(saved.Settings)
		body.App.ListenHint = hostaddr.ListenHint(body.App.HostDetected)
		body.Reach, body.Targets = s.reach.get(s.Engine, saved)
		body.Host = s.hostState(r, saved.Settings)
		body.Edge = s.edgeState(r, saved, body.Host.Online)
	}
	reply.JSON(w, http.StatusOK, body)
	return nil
}

func (s *Server) trustURL() string {
	return config.SecureURL(config.ReservedDomain, s.Engine.HTTPSPort) + caddy.TrustPath
}

// reachCache 先回上次的結果，背景再重新檢查。目標沒回應時要等逾時，不能讓畫面跟著卡住。
type reachCache struct {
	mu      sync.Mutex
	at      time.Time
	busy    bool
	results map[string]string
	targets targetStates
}

const reachTTL = 4 * time.Second

func (r *reachCache) get(e *engine.Engine, c config.Config) (map[string]string, targetStates) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.busy && time.Since(r.at) > reachTTL {
		r.busy = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			found := e.Reach(ctx, c)
			targets, err := e.Targets(ctx, c)
			if err != nil { // Caddy 正在重新啟動，畫面上方會說
				targets = targetStates{}
			}
			r.mu.Lock()
			defer r.mu.Unlock()
			r.results, r.targets, r.at, r.busy = found, targets, time.Now(), false
		}()
	}
	if r.results == nil {
		return map[string]string{}, targetStates{}
	}
	return r.results, r.targets
}

// expire 讓下一次查詢重新檢查，用在改了網域之後。
func (r *reachCache) expire() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.at = time.Time{}
}
