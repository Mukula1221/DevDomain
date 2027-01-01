package host

import (
	"net/http"

	"devdomain/internal/host/control"
	"devdomain/internal/host/runner"
	"devdomain/internal/reply"
	"devdomain/internal/storage"
	"devdomain/lang"
)

// serveStorage 是這台電腦上留下來的資料用了多少，和清掉以前的。信件在 edge 那邊。
func (a *agent) serveStorage(answer func(string, func(*http.Request) (any, error))) {
	logs := a.o.Path("logs")
	answer("GET "+control.Path+"storage", func(*http.Request) (any, error) {
		servers, err := runner.Used(logs)
		if err != nil {
			return nil, err
		}
		events := storage.Item{Kind: storage.Events}
		events.Bytes, events.Oldest, err = a.diary.log.Used()
		return []storage.Item{servers, events}, err
	})
	cut := func(really bool) func(r *http.Request) (any, error) {
		return func(r *http.Request) (any, error) {
			before, err := storage.ParseBefore(r.URL.Query().Get("before"))
			if err != nil {
				return nil, reply.Because(http.StatusBadRequest, err)
			}
			switch r.PathValue("kind") {
			case storage.Servers:
				return a.runner.Cut(logs, before, really)
			case storage.Events:
				return a.diary.log.Cut(before, really, control.ByWho(r))
			}
			return nil, reply.Because(http.StatusNotFound, lang.T("不支援這個功能"))
		}
	}
	answer("GET "+control.Path+"storage/{kind}", cut(false))
	answer("DELETE "+control.Path+"storage/{kind}", cut(true))
}
