package api

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/events"
	"devdomain/internal/host/control"
	"devdomain/internal/login"
	"devdomain/internal/reply"
	"devdomain/lang"
)

// loginCookie 是登入之後的 cookie。
const loginCookie = "dd_login"

// loginView 是有沒有設密碼、有沒有產生過 token。
type loginView struct {
	On    bool `json:"on"`
	Token bool `json:"token"`
}

func (s *Server) loginView() loginView {
	on, _ := s.Engine.Login.On() // 讀不出來時進不到這裡
	return loginView{On: on, Token: s.Engine.Login.HasToken()}
}

// signed 是不用密碼，或已經登入了。
func (s *Server) signed(r *http.Request) bool {
	if on, _ := s.Engine.Login.On(); !on {
		return true
	}
	c, err := r.Cookie(loginCookie)
	return err == nil && s.Engine.Login.Signed(c.Value)
}

// byProgram 是帶著 token 的程式，例如 AI 工具和 Prometheus。
func (s *Server) byProgram(r *http.Request) bool {
	kind, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	return strings.EqualFold(kind, "Bearer") && s.Engine.Login.Allows(strings.TrimSpace(token))
}

// byHost 是電腦上的背景程式，更新時要看新版起來了沒。
func (s *Server) byHost(r *http.Request) bool {
	return s.Engine.HostToken != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get(control.TokenHeader)), []byte(s.Engine.HostToken)) == 1
}

// signIn 擋掉還沒登入的。also 是除了登入之外，還有誰可以用。
func (s *Server) signIn(next http.Handler, also func(r *http.Request) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.signed(r) || (also != nil && also(r)) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("WWW-Authenticate", "Bearer")
		w.Header().Set("Cache-Control", "no-store")
		e := reply.New("login", "", lang.T("必須先登入管理畫面，程式則需提供 token")).Said(s.speaks(r))
		e.Command = s.forgot()
		reply.JSON(w, http.StatusUnauthorized, e)
	})
}

// forgot 是忘記密碼時要執行的指令。只用 docker run 開的，電腦上沒有 devdomain 可以用。
func (s *Server) forgot() string {
	if s.Engine.HostToken == "" {
		return "docker exec devdomain devdomain password"
	}
	return s.Engine.Command("password")
}

// check 看密碼對不對。field 是哪一格填錯了。
func (s *Server) check(w http.ResponseWriter, r *http.Request, field, plain string) error {
	l := s.Engine.Login
	wait, err := l.Check(plain)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, login.ErrWait):
		w.Header().Set("Retry-After", strconv.Itoa(int((wait+time.Second-1)/time.Second)))
		return reply.Because(http.StatusTooManyRequests, err)
	case errors.Is(err, login.ErrWrong):
		if n := l.Failed(); n%5 == 0 {
			s.Engine.Note(r.Context(), events.Event{Kind: events.Settings, Bad: true, Say: lang.T("管理畫面的密碼連續輸入錯誤{times}次", n)})
		}
		return config.Problems{config.NewProblem("", field, login.ErrWrong)}
	}
	return err
}

// begin 讓這個瀏覽器登入。
func (s *Server) begin(w http.ResponseWriter, r *http.Request) error {
	c, err := s.Engine.Store.Load()
	if err != nil {
		c.Settings = config.DefaultSettings() // 設定檔壞掉時也要進得來，才能還原
	}
	lifetime, err := config.ParseDuration(c.Settings.LoginFor)
	if err != nil {
		return err
	}
	value, err := s.Engine.Login.Begin(lifetime)
	if err != nil {
		return err
	}
	http.SetCookie(w, s.cookie(r, value, int(lifetime/time.Second)))
	return nil
}

func (s *Server) cookie(r *http.Request, value string, age int) *http.Cookie {
	return &http.Cookie{Name: loginCookie, Value: value, Path: "/", MaxAge: age, HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.Header.Get("X-Forwarded-Proto") == "https"}
}

func (s *Server) enter(w http.ResponseWriter, r *http.Request) error {
	var b struct{ Password string }
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	if err := s.check(w, r, "password", b.Password); err != nil {
		return err
	}
	if err := s.begin(w, r); err != nil {
		return err
	}
	return ok(w)
}

func (s *Server) leave(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(loginCookie); err == nil {
		if err := s.Engine.Login.End(c.Value); err != nil {
			return err
		}
	}
	http.SetCookie(w, s.cookie(r, "", -1))
	return ok(w)
}

// changePassword 設定、改掉或拿掉密碼。已經有密碼時，要先輸入現在的，別人趁你離開座位時才改不了。
func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) error {
	var b struct{ Now, Password string }
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	l := s.Engine.Login
	on, err := l.On()
	if err != nil {
		return err
	}
	if on {
		if err := s.check(w, r, "now", b.Now); err != nil {
			return err
		}
	}
	if b.Password == "" {
		if err := l.Off(); err != nil {
			return err
		}
		http.SetCookie(w, s.cookie(r, "", -1))
		s.Engine.Note(r.Context(), events.Event{Kind: events.Settings, Say: lang.T("移除管理畫面的密碼")})
		return ok(w)
	}
	if err := l.Set(b.Password); err != nil {
		if said, is := err.(*lang.Text); is {
			return config.Problems{config.NewProblem("", "password", said)}
		}
		return err
	}
	if err := s.begin(w, r); err != nil { // 改密碼會讓全部的登入失效，正在用的這個要重新登入
		return err
	}
	s.Engine.Note(r.Context(), events.Event{Kind: events.Settings, Say: lang.T("設定管理畫面的密碼")})
	return ok(w)
}

func (s *Server) newToken(w http.ResponseWriter, r *http.Request) error {
	token, err := s.Engine.Login.NewToken()
	if err != nil {
		return err
	}
	s.Engine.Note(r.Context(), events.Event{Kind: events.Settings, Say: lang.T("產生程式用的 token，舊的 token 失效")})
	w.Header().Set("Cache-Control", "no-store")
	reply.JSON(w, http.StatusOK, map[string]string{"token": token})
	return nil
}

func (s *Server) dropToken(w http.ResponseWriter, r *http.Request) error {
	if err := s.Engine.Login.DropToken(); err != nil {
		return err
	}
	s.Engine.Note(r.Context(), events.Event{Kind: events.Settings, Say: lang.T("刪除程式用的 token")})
	return ok(w)
}
