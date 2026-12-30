package registry

import (
	"slices"

	"devdomain/internal/config"
)

// Note 是一個 container，或整個 compose 專案的說明。用名稱認，重新建立之後還在。
type Note struct {
	Need
	Note string `json:"note"`
}

func (r *Registry) note(n Need) string {
	if i := slices.IndexFunc(r.data.Notes, func(x Note) bool { return x.same(n) }); i >= 0 {
		return r.data.Notes[i].Note
	}
	return ""
}

// SaveNote 改一個 container 的說明，空白是拿掉。
func (r *Registry) SaveNote(n Need, text string) error {
	text = config.CleanNote(text)
	if message := config.NoteProblem(text); message != nil {
		return config.Problems{config.NewProblem("", "note", message)}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.data.Notes = slices.DeleteFunc(slices.Clone(r.data.Notes), func(x Note) bool { return x.same(n) })
	if text != "" {
		r.data.Notes = append(r.data.Notes, Note{n, text})
	}
	return r.save()
}
