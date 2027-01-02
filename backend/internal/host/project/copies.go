package project

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Copies 列出專案的每一份：主資料夾排第一，再來是每個 worktree。
// 讀的是 git 自己記的檔案，跟 git worktree list 的結果一樣，但是不用每次都執行 git。
func Copies(main string) []Place {
	var out []Place
	add := func(root string) {
		if p, ok := readGit(root); ok && p.Main == main && !slices.ContainsFunc(out, func(x Place) bool { return x.Copy == p.Copy }) {
			out = append(out, p)
		}
	}
	if _, err := os.Stat(filepath.Join(main, ".git")); err == nil {
		add(main)
	}
	for _, git := range []string{filepath.Join(main, ".git"), main + ".git", main} { // 後面兩種是 bare repo
		list := filepath.Join(git, "worktrees")
		entries, _ := os.ReadDir(list) // 沒有 worktree 時沒有這個資料夾
		for _, e := range entries {
			b, err := os.ReadFile(filepath.Join(list, e.Name(), "gitdir"))
			if err != nil {
				continue
			}
			file := filepath.FromSlash(strings.TrimSpace(string(b)))
			if !filepath.IsAbs(file) {
				file = filepath.Join(list, e.Name(), file)
			}
			if root, err := filepath.EvalSymlinks(filepath.Dir(file)); err == nil { // 資料夾刪掉之後，git 的記錄還會留一陣子
				add(root)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Place) int { return strings.Compare(a.Copy, b.Copy) })
	return out
}
