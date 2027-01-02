package api

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"strings"

	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/reply"
	"devdomain/lang"
)

type siteBody struct {
	Site     config.Site `json:"site"`
	Password string      `json:"password"`
	Position *int        `json:"position"`
}

func (b siteBody) input() engine.SiteInput {
	return engine.SiteInput{Site: b.Site, Password: b.Password, Position: b.Position}
}

func (s *Server) createSite(w http.ResponseWriter, r *http.Request) error {
	var b siteBody
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	b.Site.ID = ""
	return s.saveSite(w, r, b)
}

func (s *Server) updateSite(w http.ResponseWriter, r *http.Request) error {
	var b siteBody
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	b.Site.ID = r.PathValue("id")
	return s.saveSite(w, r, b)
}

func (s *Server) saveSite(w http.ResponseWriter, r *http.Request, b siteBody) error {
	saved, err := s.Engine.SaveSite(r.Context(), b.input())
	if err != nil {
		return err
	}
	s.reach.expire()
	reply.JSON(w, http.StatusOK, saved)
	return nil
}

func (s *Server) deleteSite(w http.ResponseWriter, r *http.Request) error {
	if err := s.Engine.DeleteSite(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	return ok(w)
}

func (s *Server) siteAction(w http.ResponseWriter, r *http.Request) error {
	action := r.PathValue("action")
	if action != "start" && action != "pause" {
		return reply.Because(http.StatusNotFound, lang.T("不支援這個動作"))
	}
	if err := s.Engine.PauseSite(r.Context(), r.PathValue("id"), action == "pause"); err != nil {
		return err
	}
	return ok(w)
}

func (s *Server) reorder(w http.ResponseWriter, r *http.Request) error {
	var b struct{ IDs []string }
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	if err := s.Engine.Reorder(r.Context(), b.IDs); err != nil {
		return err
	}
	return ok(w)
}

func (s *Server) preview(w http.ResponseWriter, r *http.Request) error {
	var b siteBody
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	c, err := s.Engine.Store.Load()
	if err != nil {
		return err
	}
	text := s.Engine.PreviewSite(c, b.Site)
	reply.JSON(w, http.StatusOK, map[string]string{"caddyfile": text})
	return nil
}

// getFolders 列出 sites 裡面的資料夾，給「資料夾網站」選。最多往下看三層。
func (s *Server) getFolders(w http.ResponseWriter, _ *http.Request) error {
	folders := []string{}
	root := os.DirFS(s.Engine.SitesDir)
	err := fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == "." && errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll // 沒有掛資料夾進來
			}
			return err
		}
		if !d.IsDir() || path == "." {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" || strings.Count(path, "/") >= s.Engine.SitesDepth || len(folders) >= s.Engine.SitesMax {
			return fs.SkipDir
		}
		folders = append(folders, path)
		return nil
	})
	if err != nil {
		return lang.T("無法讀取 sites 資料夾：{why}", err)
	}
	reply.JSON(w, http.StatusOK, folders)
	return nil
}
