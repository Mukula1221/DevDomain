package api

import (
	"mime"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/filter"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
	"devdomain/internal/reply"
	"devdomain/lang"
)

// captures 是「記錄完整內容」用的。
func (s *Server) captures(handle func(pattern string, h func(w http.ResponseWriter, r *http.Request) error)) {
	handle("GET /api/captures", s.getCaptures)
	handle("GET /api/captures/usage", s.getCaptureUsage)
	handle("POST /api/captures/watch", s.watch)
	handle("POST /api/captures/clear", s.clearCaptures)
	handle("GET /api/captures/{id}", s.getCapture)
	handle("GET /api/captures/{id}/{part}", s.getContent)
	handle("GET /api/captures/{id}/messages", s.getCaptureMessages)
	handle("POST /api/captures/{id}/replay", s.replayCapture)
}

// watch 打開或關掉「記錄完整內容」。of 是哪些網域和專案。
func (s *Server) watch(w http.ResponseWriter, r *http.Request) error {
	var b struct {
		Of []string
		On bool
	}
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	wanted := map[string]engine.Watched{}
	if b.On {
		c, err := s.Engine.Store.Load()
		if err != nil {
			return err
		}
		if wanted, err = s.toWatch(r, c, b.Of); err != nil {
			return err
		}
	}
	if b.On {
		s.Filter.Resume() // 之前寫不進去停下來的話，再試一次
	}
	err := s.Engine.Watch(r.Context(), func(all engine.Watching) {
		for _, key := range b.Of {
			if delete(all, key); b.On {
				all[key] = wanted[key]
			}
		}
	})
	if err != nil {
		return err
	}
	return ok(w)
}

func (s *Server) toWatch(r *http.Request, c config.Config, of []string) (map[string]engine.Watched, error) {
	now := time.Now()
	var until time.Time // 沒有寫時間就一直記
	if c.Settings.InspectFor != "" {
		keep, err := config.ParseDuration(c.Settings.InspectFor)
		if err != nil {
			return nil, err
		}
		until = now.Add(keep)
	}
	out := map[string]engine.Watched{}
	var projects []registry.ProjectState
	for _, key := range of {
		id, isProject := engine.ProjectOf(key)
		if !isProject {
			if !slices.ContainsFunc(c.Sites, func(x config.Site) bool { return engine.SiteKey(x.ID) == key }) {
				return nil, engine.ErrGone
			}
			out[key] = engine.Watched{Since: now, Until: until}
			continue
		}
		if projects == nil {
			host := s.Engine.Host(c.Settings)
			if host == nil {
				return nil, reply.Because(http.StatusNotFound, lang.T("專案已從清單移除"))
			}
			state, err := host.State(r.Context())
			if err != nil {
				return nil, reply.Because(http.StatusServiceUnavailable, err)
			}
			projects = state.Projects
		}
		i := slices.IndexFunc(projects, func(p registry.ProjectState) bool { return p.ID == id })
		if i < 0 {
			return nil, reply.Because(http.StatusNotFound, lang.T("專案已從清單移除"))
		}
		out[key] = engine.Watched{Since: now, Until: until, Hosts: view.Hosts(projects[i], "")}
	}
	return out, nil
}

// watched 是從什麼時候開始記、記到什麼時候。一直記的沒有 until。
type watched struct {
	Since time.Time `json:"since"`
	Until time.Time `json:"until,omitzero"`
}

func (s *Server) watching() map[string]watched {
	out := map[string]watched{}
	for key, x := range s.Engine.Watching() {
		out[key] = watched{x.Since, x.Until}
	}
	return out
}

// getCaptures 收的條件和筆數跟 getLogs 一樣，兩份才對得起來。沒有變的時候 entries 是 null。
func (s *Server) getCaptures(w http.ResponseWriter, r *http.Request) error {
	f, err := filterOf(r)
	if err != nil {
		return err
	}
	next := strconv.FormatInt(s.Filter.Tick(), 10) // 先問再列，中間又變了的話，下一次會再列一次
	out := struct {
		Entries []filter.Summary `json:"entries"`
		Older   int              `json:"older"` // 這些之後還有幾筆，是連線記錄裡沒有的
		More    bool             `json:"more"`  // older 沒有算完，實際上更多
		Next    string           `json:"next"`
		Stopped string           `json:"stopped"` // 為什麼停止記錄，沒有停是空白
	}{Next: next}
	if why := s.Filter.Stopped(); why != nil {
		out.Stopped = why.In(s.speaks(r))
	}
	if r.URL.Query().Get("after") != next {
		page := s.Filter.Page(f, accesslog.Oldest(s.Engine.AccessLog()), logLimit(r))
		out.Entries, out.Older, out.More = page.Entries, page.Older, page.More
	}
	reply.JSON(w, http.StatusOK, out)
	return nil
}

// getCaptureUsage 是記下的有幾筆、用了多少空間。有寫 of 的話，只算那幾個網域和專案的筆數。
func (s *Server) getCaptureUsage(w http.ResponseWriter, r *http.Request) error {
	count, bytes := s.Filter.Usage(r.URL.Query()["of"])
	reply.JSON(w, http.StatusOK, map[string]int64{"count": int64(count), "bytes": bytes})
	return nil
}

func gone() error { return reply.Because(http.StatusNotFound, filter.ErrNoRecord) }

func (s *Server) getCapture(w http.ResponseWriter, r *http.Request) error {
	d, found := s.Filter.Detail(r.PathValue("id"))
	if !found {
		return gone()
	}
	reply.JSON(w, http.StatusOK, d)
	return nil
}

// 可以直接顯示的圖片。其他的一律當成檔案，網頁在這裡打開的話，裡面的程式會有管理畫面的權限。
var pictures = []string{"image/png", "image/jpeg", "image/gif", "image/webp", "image/avif", "image/bmp", "image/x-icon", "image/vnd.microsoft.icon", "image/svg+xml"}

func (s *Server) getContent(w http.ResponseWriter, r *http.Request) error {
	which, known := map[string]filter.Side{"request": filter.Ask, "response": filter.Reply}[r.PathValue("part")]
	if !known {
		return reply.Because(http.StatusNotFound, lang.T("不支援這個功能"))
	}
	c, found := s.Filter.Content(r.PathValue("id"), which)
	d, still := s.Filter.Detail(r.PathValue("id"))
	if !found || !still {
		return gone()
	}
	h := w.Header()
	kind, _, _ := mime.ParseMediaType(c.Type)
	h.Set("Content-Type", "application/octet-stream")
	if slices.Contains(pictures, kind) && !c.Raw {
		h.Set("Content-Type", kind)
	}
	if h.Get("Content-Type") != kind || r.URL.Query().Has("download") {
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": fileName(d.URI, c.Type)}))
	}
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	h.Set("Cache-Control", "no-store")
	w.Write(c.Data) // 對方已經斷線的話，寫不進去也沒關係
	return nil
}

// fileName 用網址的最後一段當檔名。
func fileName(uri, kind string) string {
	name := "content"
	if u, err := url.ParseRequestURI(uri); err == nil {
		if last := path.Base(u.Path); last != "/" && last != "." {
			name = last
		}
	}
	if path.Ext(name) == "" {
		if all, err := mime.ExtensionsByType(kind); err == nil && len(all) > 0 {
			name += all[0]
		}
	}
	return name
}

func (s *Server) getCaptureMessages(w http.ResponseWriter, r *http.Request) error {
	after, _ := strconv.Atoi(r.URL.Query().Get("after")) // 看不懂就從頭開始
	if _, found := s.Filter.Detail(r.PathValue("id")); !found {
		return gone()
	}
	all, from := s.Filter.Messages(r.PathValue("id"), after)
	reply.JSON(w, http.StatusOK, map[string]any{"messages": all, "from": from})
	return nil
}

func (s *Server) replayCapture(w http.ResponseWriter, r *http.Request) error {
	var b struct{ Change *filter.Change }
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	id, err := s.Filter.Replay(r.PathValue("id"), b.Change)
	switch {
	case err == filter.ErrNoRecord:
		return gone()
	case err != nil:
		return reply.Because(http.StatusConflict, err)
	}
	reply.JSON(w, http.StatusOK, map[string]string{"uuid": id})
	return nil
}

func (s *Server) clearCaptures(w http.ResponseWriter, r *http.Request) error {
	var b struct{ Of []string } // 沒有寫就是全部
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	if err := s.Filter.Clear(b.Of); err != nil {
		return err
	}
	return ok(w)
}

func (s *Server) getCache(w http.ResponseWriter, r *http.Request) error {
	n, used := s.Filter.CacheUsage(r.PathValue("id"))
	reply.JSON(w, http.StatusOK, map[string]int64{"entries": int64(n), "bytes": used})
	return nil
}

func (s *Server) clearCache(w http.ResponseWriter, r *http.Request) error {
	s.Filter.ClearCache(r.PathValue("id"))
	return ok(w)
}
