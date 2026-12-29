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
func download(w http.ResponseWriter, f export.Format, what string, write func(io.Writer) error) error {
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
	log.Printf("%s: %s", what, mask.Text(lang.Say(lang.Console(), err)))
	panic(http.ErrAbortHandler)
}

// formatOf 是網址上選的格式，沒寫就用 CSV。
func formatOf(r *http.Request, all []export.Format) (export.Format, error) {
	name := r.URL.Query().Get("format")
	if name == "" {
		return export.Table, nil
	}
	f, err := export.Find(all, name)
	if err != nil {
		return f, reply.Because(http.StatusBadRequest, err)
	}
	return f, nil
}

func (s *Server) exportLogs(w http.ResponseWriter, r *http.Request) error {
	f, err := formatOf(r, export.Requests)
	if err != nil {
		return err
	}
	q, now := r.URL.Query(), time.Now()
	filter := accesslog.Filter{Hosts: q["host"], Status: q.Get("status"), Search: q.Get("search")}
	for _, x := range []struct {
		name string
		at   *time.Time
	}{{"since", &filter.Since}, {"until", &filter.Until}} {
		if text := q.Get(x.name); text != "" {
			if *x.at, err = accesslog.Moment(text, now); err != nil {
				return reply.Because(http.StatusBadRequest, err)
			}
		}
	}
	if err := filter.Check(); err != nil {
		return reply.Because(http.StatusBadRequest, err)
	}
	return download(w, f, "requests", func(out io.Writer) error {
		return export.Write(out, f, export.Source{Path: s.Engine.AccessLog(), Here: s.Engine.Here(), Filter: filter, Raw: q.Get("raw") == "1", Version: s.Version, Kept: s.Filter})
	})
}

func (s *Server) exportMessages(w http.ResponseWriter, r *http.Request) error {
	f, err := formatOf(r, export.Notes)
	if err != nil {
		return err
	}
	return download(w, f, "caddy", func(out io.Writer) error {
		return export.WriteMessages(out, f, s.Engine.RuntimeLog(), time.Time{})
	})
}

func (s *Server) exportEvents(w http.ResponseWriter, r *http.Request) error {
	f, err := formatOf(r, export.Notes)
	if err != nil {
		return err
	}
	c := s.speaks(r)
	return download(w, f, "events", func(out io.Writer) error {
		return export.WriteEvents(out, f, c, func(add func(events.Entry) error) error { return s.Engine.EachEvent(r.Context(), c, add) })
	})
}

func (s *Server) exportStats(w http.ResponseWriter, r *http.Request) error {
	window, err := spanOf(r)
	if err != nil {
		return err
	}
	table, err := s.Engine.Stats.Table(window, r.URL.Query()["host"])
	if err != nil {
		return err
	}
	return download(w, export.Table, "stats", func(out io.Writer) error { return export.WriteStats(out, table) })
}

func spanOf(r *http.Request) (stats.Window, error) {
	name := r.URL.Query().Get("range")
	window, known := stats.Span(name, time.Now())
	if !known {
		return window, reply.Because(http.StatusBadRequest, lang.T("沒有{range}這個範圍", name))
	}
	return window, nil
}
