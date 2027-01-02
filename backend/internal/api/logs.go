package api

import (
	"net/http"
	"strconv"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/events"
	"devdomain/internal/reply"
)

// 一次最多給幾筆，沒寫的話給幾筆。畫面按「載入更多」會要多一點。
const mostLogs, someLogs = 10_000, 500

func logLimit(r *http.Request) int {
	n, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || n < 1 {
		return someLogs
	}
	return min(n, mostLogs)
}

// filterOf 是網址上寫的條件。看畫面、算筆數、匯出和清除都用這一份，結果才會一樣。
func filterOf(r *http.Request) (accesslog.Filter, error) {
	q, now := r.URL.Query(), time.Now()
	f := accesslog.Filter{Hosts: q["host"], Status: q.Get("status"), Method: q.Get("method"), Search: q.Get("search")}
	err := f.Check()
	for _, x := range []struct {
		name string
		at   *time.Time
	}{{"since", &f.Since}, {"until", &f.Until}} {
		if text := q.Get(x.name); text != "" && err == nil {
			*x.at, err = accesslog.Moment(text, now)
		}
	}
	if err != nil {
		return f, reply.Because(http.StatusBadRequest, err)
	}
	return f, nil
}

// eventsOf 跟 filterOf 一樣，給事件用。事件看的是哪個專案和哪筆網域，不是網址。
func eventsOf(r *http.Request) (events.Filter, error) {
	f, err := filterOf(r)
	q := r.URL.Query()
	return events.Filter{Since: f.Since, Until: f.Until, Bad: f.Status != "", Search: f.Search, Projects: q["project"], Sites: q["site"]}, err
}

func (s *Server) getLogs(w http.ResponseWriter, r *http.Request) error {
	f, err := filterOf(r)
	if err != nil {
		return err
	}
	page, err := accesslog.Requests(s.Engine.AccessLog(), s.Engine.Here(), r.URL.Query().Get("after"), f, logLimit(r))
	if err != nil {
		return err
	}
	reply.JSON(w, http.StatusOK, page)
	return nil
}

func (s *Server) getMessages(w http.ResponseWriter, r *http.Request) error {
	f, err := filterOf(r)
	if err != nil {
		return err
	}
	page, err := accesslog.Messages(s.Engine.RuntimeLog(), r.URL.Query().Get("after"), f, logLimit(r))
	if err != nil {
		return err
	}
	reply.JSON(w, http.StatusOK, page)
	return nil
}

func (s *Server) getEvents(w http.ResponseWriter, r *http.Request) error {
	f, err := eventsOf(r)
	if err != nil {
		return err
	}
	page, err := s.Engine.EventsPage(r.Context(), r.URL.Query().Get("after"), f, logLimit(r), s.speaks(r))
	if err != nil {
		return err
	}
	reply.JSON(w, http.StatusOK, page)
	return nil
}
