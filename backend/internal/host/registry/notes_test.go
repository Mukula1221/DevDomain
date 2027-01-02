package registry

import (
	"errors"
	"strings"
	"testing"

	"devdomain/internal/config"
)

func TestNotes(t *testing.T) {
	r := open(t)
	whole := Need{Engine: "docker", File: "/shop/compose.yaml", Project: "shop"}
	db := Need{Engine: "docker", Name: "shop-db-1", File: "/shop/compose.yaml", Project: "shop", Service: "db"}
	if err := errors.Join(r.SaveNote(whole, "整組"), r.SaveNote(db, "  訂單\r\n和會員 ")); err != nil {
		t.Fatal(err)
	}
	r.SetCrates([]Crate{{Engine: "docker", Name: "shop-db-1", File: "/shop/compose.yaml", Project: "shop", State: "running"}}, []string{"docker"}, nil)
	if a, b := r.StateOf(whole).Note, r.StateOf(db).Note; a != "整組" || b != "訂單 和會員" {
		t.Errorf("得到 %q %q", a, b)
	}
	again, err := Open(r.file) // 重新打開還在
	if err != nil || len(again.State().Notes) != 2 {
		t.Errorf("得到 %+v %v", again.State().Notes, err)
	}
	var ps config.Problems
	if err := r.SaveNote(db, strings.Repeat("字", config.NoteMax+1)); !errors.As(err, &ps) || ps[0].Field != "note" {
		t.Errorf("太長得到 %v", err)
	}
	if err := r.SaveNote(db, ""); err != nil || len(r.State().Notes) != 1 || r.StateOf(db).Note != "" {
		t.Errorf("清空之後 %+v %v", r.State().Notes, err)
	}
	if a, b := whole.Key(), (Need{Engine: "docker", Name: "shop"}).Key(); a == b {
		t.Errorf("整組和同名的 container 要分得開，都是 %q", a)
	}
}

// 複本用同一份規則，但是怎麼改都不影響原本的。
func TestTrial(t *testing.T) {
	r := open(t)
	set(t, r, server("/w/shop", "", "web", 3000, 1), server("/w/blog", "", "web", 4000, 2))
	shop := id(t, r, "shop")
	trial, err := r.Trial()
	if err != nil {
		t.Fatal(err)
	}
	p := r.State().Projects[0].Project
	for _, x := range r.State().Projects {
		if x.ID == shop {
			p = x.Project
		}
	}
	p.Name, p.Note = "blog", strings.Repeat("字", 101)
	var ps config.Problems
	if err := trial.Save(p); !errors.As(err, &ps) || len(ps) != 2 {
		t.Errorf("名稱重複又太長，得到 %v", err)
	}
	p.Name, p.Note = "store", "賣東西的"
	if err := trial.Save(p); err != nil {
		t.Error(err)
	}
	if _, err := trial.SaveGroup(Group{Name: "all", Members: []Member{{Project: shop}}}); err != nil {
		t.Error(err)
	}
	if s := r.State(); len(s.Groups) != 0 || id(t, r, "shop") != shop {
		t.Errorf("原本的不能變，得到 %+v", s)
	}
	if err := r.Save(p); err != nil || r.State().Projects[0].Note+r.State().Projects[1].Note != "賣東西的" {
		t.Errorf("真的存之後 %v", err)
	}
}
