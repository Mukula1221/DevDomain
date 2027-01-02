package registry

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	"devdomain/internal/host/project"
)

// Stray 是資料夾不見了的伺服器。
type Stray struct{ Project, Folder, Server string }

// Strays 列出資料夾不見了、使用者也沒有設定過的伺服器。通常是測試程式的暫存資料夾，執行時開過 port 才被記下來。
// linked 是有沒有網域指到，有的也算設定過。網域存在 container 那邊，要由外面說。
func (r *Registry) Strays(linked func(project, server string) bool) []Stray {
	r.mu.RLock()
	var out []Stray
	for _, p := range r.data.Projects {
		var some []Stray
		for _, s := range p.Servers {
			auto := s == Server{Path: s.Path, Label: s.Label, Port: s.Port}
			busy := slices.ContainsFunc(r.of(p.ID), func(x Running) bool { return x.Place.Server == s.Path }) ||
				slices.ContainsFunc(r.jobs, func(j Job) bool { return j.Project == p.ID && j.Server == s.Path })
			if auto && !busy && !r.arranged(p.ID, s.Path) && !linked(p.ID, s.Path) {
				some = append(some, Stray{p.ID, p.Folder, s.Path})
			}
		}
		if len(some) == len(p.Servers) && !r.untouched(p) { // 全部拿掉的話，專案的設定也會不見
			continue
		}
		out = append(out, some...)
	}
	r.mu.RUnlock()
	missing := func(folder string) bool { _, err := os.Stat(folder); return errors.Is(err, fs.ErrNotExist) }
	return slices.DeleteFunc(out, func(s Stray) bool {
		if missing(s.Folder) { // 整個專案都不見時畫面會問，可能只是外接硬碟沒有插
			return true
		}
		roots := []string{s.Folder}
		for _, c := range project.Copies(s.Folder) {
			roots = append(roots, c.Root)
		}
		return slices.ContainsFunc(roots, func(root string) bool { return !missing(filepath.Join(root, filepath.FromSlash(s.Server))) })
	})
}

// arranged 是使用者在群組裡把這個伺服器排到後面。存群組時每個伺服器都會寫上第 1 步，所以第 1 步不算。
func (r *Registry) arranged(id, server string) bool {
	return slices.ContainsFunc(r.data.Groups, func(g Group) bool {
		return slices.ContainsFunc(g.Members, func(m Member) bool { return m.Project == id && m.Steps[server] > 1 })
	})
}

// untouched 是自動加進來之後，使用者沒有改過專案的設定，也沒有放進群組。
func (r *Registry) untouched(p Project) bool {
	auto := Project{ID: p.ID, Folder: p.Folder, Name: project.Slug(filepath.Base(p.Folder)), With: p.With, Servers: p.Servers}
	return reflect.DeepEqual(p, auto) && !slices.ContainsFunc(r.data.Groups, func(g Group) bool {
		return slices.ContainsFunc(g.Members, func(m Member) bool { return m.Project == p.ID })
	})
}
