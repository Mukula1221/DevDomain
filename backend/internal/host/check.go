package host

import (
	"context"
	"errors"
	"net/http"

	"devdomain/internal/config"
	"devdomain/internal/host/registry"
	"devdomain/internal/reply"
	"devdomain/lang"
)

// check 看使用者填的對不對，不會存。填表單的時候會一直問，所以要執行別的程式才知道的不看，例如 port 有沒有被佔用。
func (a *agent) check(r *http.Request) (any, error) {
	trial, err := a.registry.Trial()
	if err != nil {
		return nil, err
	}
	switch what := r.PathValue("what"); what {
	case "project":
		var p registry.Project
		if err = reply.Read(r, &p); err == nil {
			err = trial.Save(p)
		}
	case "group":
		var g registry.Group
		if err = reply.Read(r, &g); err == nil {
			_, err = trial.SaveGroup(g)
		}
	case "add":
		var n registry.Addition
		if err = reply.Read(r, &n); err == nil {
			_, err = trial.Add(n)
		}
	case "settings":
		s := registry.DefaultSettings()
		if err = reply.Read(r, &s); err == nil {
			err = trial.SaveSettings(s)
		}
	case "stack":
		var s registry.Stack
		if err = reply.Read(r, &s); err == nil {
			err = a.tryStack(r.Context(), trial, s)
		}
	default:
		err = reply.Because(http.StatusNotFound, lang.T("沒有「{what}」這個操作", what))
	}
	if err != nil {
		return nil, refused(err)
	}
	return struct{}{}, nil
}

// tryStack 兩邊的規則都看，才能一次列出全部有問題的欄位。
func (a *agent) tryStack(ctx context.Context, trial *registry.Registry, s registry.Stack) error {
	_, _, _, wait := a.registry.Watching()
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	if s.Values == nil {
		s.Values = map[string]string{}
	}
	var all config.Problems
	first := a.checkStack(ctx, &s, a.plans.known)
	_, second := trial.SaveStack(s)
	for _, err := range []error{first, second} {
		var ps config.Problems
		if errors.As(err, &ps) {
			all = append(all, ps...)
		} else if err != nil {
			return err
		}
	}
	if len(all) > 0 {
		return all
	}
	return nil
}
