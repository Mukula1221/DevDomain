package api

import (
	"net/http"

	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/reply"
	"devdomain/lang"
)

// checkInput 看填的對不對，不會存。填表單的時候會一直問。
func (s *Server) checkInput(w http.ResponseWriter, r *http.Request) error {
	var err error
	switch what := r.PathValue("what"); what {
	case "site":
		var b siteBody
		if err = reply.Read(r, &b); err == nil {
			err = s.Engine.CheckSite(b.input())
		}
	case "forward":
		var f config.Forward
		if err = reply.Read(r, &f); err == nil {
			err = s.Engine.CheckForward(f)
		}
	case "settings":
		settings := config.DefaultSettings()
		if err = reply.Read(r, &settings); err == nil {
			err = s.Engine.CheckSettings(settings)
		}
	case "bench":
		var in engine.BenchInput
		if err = reply.Read(r, &in); err == nil {
			err = s.Engine.CheckBench(in)
		}
	case "issue":
		var b issueBody
		if err = reply.Read(r, &b); err == nil {
			err = s.Engine.CheckIssue(r.Context(), b.Names, b.Lifetime)
		}
	default:
		err = reply.Because(http.StatusNotFound, lang.T("沒有「{what}」這個操作", what))
	}
	if err != nil {
		return err
	}
	return ok(w)
}
