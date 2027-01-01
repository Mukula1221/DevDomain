package api

import (
	"io"
	"log"
	"net/http"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/events"
	"devdomain/internal/export"
	"devdomain/internal/mask"
	"devdomain/internal/reply"
	"devdomain/internal/stats"
	"devdomain/lang"
)

// sent 記得有沒有送出過內容。
type sent struct {
	http.ResponseWriter
	any bool
}

func (s *sent) Write(b []byte) (int, error) {
	s.any = true
	return s.ResponseWriter.Write(b)
}

// download 邊產生邊送。還沒送出內容就出錯的，照平常的錯誤回答。
// 已經送了一部分就只能斷線，瀏覽器才會說下載失敗，不會留下不完整的檔案。
func download(w http.ResponseWriter, r *http.Request, f export.Format, what string, write func(io.Writer) error) error {
	head := w.Header()
	head.Set("Content-Type", f.Type)
	head.Set("Content-Disposition", `attachment; filename="`+f.File(what, time.Now())+`"`)
	head.Set("Cache-Control", "no-store")
	out := &sent{ResponseWriter: w}
	err := write(out)
	if err == nil || !out.any {
		if err != nil {
			head.Del("Content-Disposition")
		}
		return err
	}
	if r.Context().Err() == nil { // 使用者按「取消」的不是錯誤
		log.Printf("%s: %s", what, mask.Text(lang.Say(lang.Console(), err)))
	}
	panic(http.ErrAbortHandler)
}

// meter 記下這次匯出讀到哪裡。畫面在網址上放一個 ticket，再用同一個來問。沒有放就不用記。
func (s *Server) meter(r *http.Request) (m *accesslog.Meter, done func()) {
	ticket := r.URL.Query().Get("ticket")
	if ticket == "" || len(ticket) > 64 {
		return nil, func() {}
	}
	m = &accesslog.Meter{}
	s.exports.Store(ticket, m)
	return m, func() { s.exports.Delete(ticket) }
}

// exportProgress 是某一次匯出讀到哪裡。total 是 0 代表不知道，或已經匯出完了。
func (s *Server) exportProgress(w http.ResponseWriter, r *http.Request) error {
	out := map[string]int64{"done": 0, "total": 0}
	if m, ok := s.exports.Load(r.PathValue("ticket")); ok {
		out["done"], out["total"] = m.(*accesslog.Meter).At()
	}
	reply.JSON(w, http.StatusOK, out)
	return nil
}

// formatOf 是網址上選的格式，沒寫就用 CSV。以前沒有寫格式的網址，下載到的要一樣。
func formatOf(r *http.Request, all []export.Format) (export.Format, error) {
	name := r.URL.Query().Get("format")
	if name == "" {
		name = "csv"
	}
	f, err := export.Find(all, name)
	if err != nil {
		return f, reply.Because(http.StatusBadRequest, err)
	}
	return f, nil
}

// counting 是只問會匯出幾筆，還不下載。
func counting(w http.ResponseWriter, r *http.Request, count func() (int, error)) (asked bool, err error) {
	if r.URL.Query().Get("count") != "1" {
		return false, nil
	}
	n, err := count()
	if err == nil {
		reply.JSON(w, http.StatusOK, map[string]int{"count": n})
	}
	return true, err
}

func (s *Server) exportLogs(w http.ResponseWriter, r *http.Request) error {
	f, err := formatOf(r, export.Requests)
	if err != nil {
		return err
	}
	filter, err := filterOf(r)
	if err != nil {
		return err
	}
	from := export.Source{Path: s.Engine.AccessLog(), Here: s.Engine.Here(), Filter: filter, Raw: r.URL.Query().Get("raw") == "1", Version: s.Version, Kept: s.Filter, Lang: s.speaks(r)}
	if asked, err := counting(w, r, func() (int, error) { return export.Count(f, from) }); asked {
		return err
	}
	var done func()
	from.Meter, done = s.meter(r)
	defer done()
	return download(w, r, f, "requests", func(out io.Writer) error { return export.Write(out, f, from) })
}

func (s *Server) exportMessages(w http.ResponseWriter, r *http.Request) error {
	f, err := formatOf(r, export.Notes)
	if err != nil {
		return err
	}
	filter, err := filterOf(r)
	if err != nil {
		return err
	}
	if asked, err := counting(w, r, func() (int, error) {
		n := 0
		err := (*accesslog.Meter)(nil).EachMessage(s.Engine.RuntimeLog(), filter.Since, func(m accesslog.Message) error {
			if filter.MatchMessage(m) {
				n++
			}
			return nil
		})
		return n, err
	}); asked {
		return err
	}
	m, done := s.meter(r)
	defer done()
	return download(w, r, f, "caddy", func(out io.Writer) error {
		return export.WriteMessages(out, f, s.speaks(r), s.Engine.RuntimeLog(), filter, m)
	})
}

func (s *Server) exportEvents(w http.ResponseWriter, r *http.Request) error {
	f, err := formatOf(r, export.Notes)
	if err != nil {
		return err
	}
	filter, err := eventsOf(r)
	if err != nil {
		return err
	}
	c := s.speaks(r)
	if asked, err := counting(w, r, func() (int, error) {
		page, err := s.Engine.EventsPage(r.Context(), "", filter, 1, c)
		return page.Matched, err
	}); asked {
		return err
	}
	return download(w, r, f, "events", func(out io.Writer) error {
		return export.WriteEvents(out, f, c, func(add func(events.Entry) error) error {
			return s.Engine.EachEvent(r.Context(), c, func(e events.Entry) error {
				if !filter.Match(e, c) {
					return nil
				}
				return add(e)
			})
		})
	})
}

func (s *Server) exportStats(w http.ResponseWriter, r *http.Request) error {
	f, err := formatOf(r, export.Tables)
	if err != nil {
		return err
	}
	window, err := spanOf(r)
	if err != nil {
		return err
	}
	table, err := s.Engine.Stats.Table(window, r.URL.Query()["host"])
	if err != nil {
		return err
	}
	return download(w, r, f, "stats", func(out io.Writer) error { return export.WriteStats(out, f, s.speaks(r), table) })
}
func spanOf(r *http.Request) (stats.Window, error) {
	name := r.URL.Query().Get("range")
	window, known := stats.Span(name, time.Now())
	if !known {
		return window, reply.Because(http.StatusBadRequest, lang.T("不支援{range}這個範圍", name))
	}
	return window, nil
}
