package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/edge"
	"devdomain/internal/edge/mailbox"
	"devdomain/internal/host/control"
	"devdomain/internal/reply"
	"devdomain/lang"
)

// edgeView 是轉送和收信現在怎樣。
type edgeView struct {
	// By 是誰在跑：host 是電腦上的背景程式，container 是管理程式自己。空白是這樣啟動的不能用
	By       string            `json:"by"`
	Online   bool              `json:"online"`
	State    *edge.State       `json:"state"`    // 連不到時是 null
	Services map[string]string `json:"services"` // 每筆轉送接到什麼服務，看不出來的沒有列
}

// edgeWait 是讀狀態時最多等多久。畫面每兩秒多就問一次，不能一直卡著。
const edgeWait = 2 * time.Second

func (s *Server) edgeState(r *http.Request, c config.Config, hostOnline bool) edgeView {
	client := s.Engine.Edge(c.Settings)
	if client == nil {
		return edgeView{}
	}
	view := edgeView{By: "container", Services: map[string]string{}}
	for _, f := range c.Forwards {
		if name := edge.ServiceOf(f); name != "" {
			view.Services[f.ID] = name
		}
	}
	if s.Engine.HostToken != "" {
		if view.By = "host"; !hostOnline { // 剛剛才問過，不用再等一次
			return view
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), edgeWait)
	defer cancel()
	var state edge.State
	if client.In(s.speaks(r)).Call(ctx, http.MethodGet, "edge", nil, &state) == nil {
		view.Online, view.State = true, &state
	}
	return view
}

// edgeRoutes 是 Port 轉送用的 API。設定由這裡改，狀態去問執行的那一邊。
func (s *Server) edgeRoutes(handle func(pattern string, h func(w http.ResponseWriter, r *http.Request) error)) {
	save := func(w http.ResponseWriter, r *http.Request, id string) error {
		var f config.Forward
		if err := reply.Read(r, &f); err != nil {
			return err
		}
		f.ID = id
		saved, err := s.Engine.SaveForward(r.Context(), f)
		if err != nil {
			return err
		}
		reply.JSON(w, http.StatusOK, saved)
		return nil
	}
	handle("POST /api/forwards", func(w http.ResponseWriter, r *http.Request) error { return save(w, r, "") })
	handle("PUT /api/forwards/{id}", func(w http.ResponseWriter, r *http.Request) error { return save(w, r, r.PathValue("id")) })
	handle("DELETE /api/forwards/{id}", func(w http.ResponseWriter, r *http.Request) error {
		if err := s.Engine.DeleteForward(r.Context(), r.PathValue("id")); err != nil {
			return err
		}
		return ok(w)
	})
	ask := func(w http.ResponseWriter, r *http.Request, method, action string) error {
		f, err := s.Engine.ForwardByID(r.PathValue("id")) // 確定是編號，才能放進網址裡
		if err != nil {
			return err
		}
		return s.askEdge(w, r, method, "edge/forward/"+f.ID+action)
	}
	handle("GET /api/forwards/{id}", func(w http.ResponseWriter, r *http.Request) error { return ask(w, r, http.MethodGet, "") })
	handle("POST /api/forwards/{id}/{action}", func(w http.ResponseWriter, r *http.Request) error {
		id := r.PathValue("id")
		switch action := r.PathValue("action"); action {
		case "start", "pause":
			if err := s.Engine.PauseForward(r.Context(), id, action == "pause"); err != nil {
				return err
			}
			return ok(w)
		case "check":
			return ask(w, r, http.MethodPost, "/check")
		}
		return reply.Because(http.StatusNotFound, lang.T("沒有這個動作"))
	})
}

// mailRoutes 是「信件」用的 API。信在執行的那一邊，這裡只負責轉達。
func (s *Server) mailRoutes(handle func(pattern string, h func(w http.ResponseWriter, r *http.Request) error)) {
	pass := func(pattern string) { // 例如 GET /api/mail/{id}/part/{n}
		method, path, _ := strings.Cut(pattern, " ")
		handle(pattern, func(w http.ResponseWriter, r *http.Request) error {
			action := strings.TrimPrefix(path, "/api/")
			for _, name := range []string{"id", "n"} {
				n, err := strconv.Atoi(r.PathValue(name))
				if err != nil && strings.Contains(path, "{"+name+"}") {
					return reply.Because(http.StatusNotFound, mailbox.ErrGone)
				}
				action = strings.ReplaceAll(action, "{"+name+"}", strconv.Itoa(n))
			}
			if q := r.URL.Query(); len(q) > 0 {
				action += "?" + q.Encode()
			}
			if strings.HasSuffix(path, "/html") { // 換掉管理畫面自己的規則
				w.Header().Set("Content-Security-Policy", edge.MailPolicy(r.URL.Query().Get("images") == "1"))
				w.Header().Set("X-DNS-Prefetch-Control", "off") // 不然還沒點連結，瀏覽器就會先去查網址
			}
			return s.askEdge(w, r, method, action)
		})
	}
	for _, pattern := range []string{
		"GET /api/mail", "GET /api/mail/{id}", "DELETE /api/mail/{id}", "POST /api/mail/{id}/read",
		"GET /api/mail/{id}/html", "GET /api/mail/{id}/raw", "GET /api/mail/{id}/part/{n}",
	} {
		pass(pattern)
	}
	handle("DELETE /api/mail", func(w http.ResponseWriter, r *http.Request) error {
		err := s.Engine.ClearMail(r.Context())
		if errors.Is(err, control.ErrDown) {
			return s.edgeDown()
		}
		if err != nil {
			return err
		}
		return ok(w)
	})
	for path, on := range map[string]bool{"/api/mail/start": true, "/api/mail/stop": false} {
		handle("POST "+path, func(w http.ResponseWriter, r *http.Request) error {
			if err := s.Engine.SetMail(r.Context(), on); err != nil {
				return err
			}
			return ok(w)
		})
	}
}

// askEdge 問執行的那一邊，回答照原樣轉達。
func (s *Server) askEdge(w http.ResponseWriter, r *http.Request, method, action string) error {
	c, err := s.Engine.Store.Load()
	if err != nil {
		return err
	}
	client := s.Engine.Edge(c.Settings)
	if client == nil {
		return reply.Because(http.StatusNotFound, lang.T("這樣啟動的 DevDomain 不能轉送 port，也不能收信"))
	}
	res, err := client.In(s.speaks(r)).Open(r.Context(), method, action, nil)
	if err != nil {
		return s.edgeDown()
	}
	defer res.Body.Close()
	for _, name := range []string{"Content-Type", "Content-Length", "Content-Disposition"} {
		if v := res.Header.Get(name); v != "" {
			w.Header().Set(name, v)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(res.StatusCode)
	if _, err := io.Copy(w, res.Body); err != nil { // 直接斷線，瀏覽器才知道檔案不完整
		panic(http.ErrAbortHandler)
	}
	return nil
}

// edgeDown 是連不到執行的那一邊。
func (s *Server) edgeDown() error {
	if s.Engine.HostToken == "" {
		return reply.Because(http.StatusServiceUnavailable, lang.T("轉送和收信還沒啟動完成"))
	}
	return reply.Because(http.StatusServiceUnavailable, lang.T("背景程式沒有在跑。在 DevDomain 的資料夾執行{command}", s.Engine.Command("up")))
}
