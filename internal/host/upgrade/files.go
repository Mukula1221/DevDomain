package upgrade

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

const (
	// listName 列出這一版有哪些檔案，更新時才知道哪些是新版不要的。tools/pack.mjs 產生的。
	listName = "files.txt"
	undoName = "undo.json"

	maxFile = 50 << 20
	maxAll  = 500 << 20
)

// kept 是使用者自己的東西，發布的檔案裡就算有也不能蓋掉。
func kept(name string) bool {
	first, _, _ := strings.Cut(name, "/")
	return first == "host" || first == ".env" || first == ".git" || (first == "sites" && name != "sites/README.txt")
}

// extract 把發布的 zip 解到 into。每個檔案前面都有一層 DevDomain-0.18.0，拿掉。
func extract(file, into string) error {
	r, err := zip.OpenReader(file)
	if err != nil {
		return lang.T("解壓縮失敗：{why}", err)
	}
	defer r.Close()
	var all int64
	for _, f := range r.File {
		_, name, _ := strings.Cut(f.Name, "/")
		if name == "" || strings.HasSuffix(name, "/") {
			continue
		}
		all += int64(f.UncompressedSize64)
		if !filepath.IsLocal(filepath.FromSlash(name)) || !f.Mode().IsRegular() || f.UncompressedSize64 > maxFile || all > maxAll {
			return lang.T("壓縮檔內容錯誤：{name}", f.Name)
		}
		if err := extractOne(f, filepath.Join(into, filepath.FromSlash(name))); err != nil {
			return lang.T("解壓縮失敗：{why}", err)
		}
	}
	return nil
}

func extractOne(f *zip.File, to string) error {
	in, err := f.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, f.Mode().Perm()|0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(in, maxFile))
	return errors.Join(err, out.Close())
}

// filesIn 是資料夾裡有哪些檔案，用 / 分隔。
func filesIn(root string) (out []string, err error) {
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name, err := filepath.Rel(root, path)
		out = append(out, filepath.ToSlash(name))
		return err
	})
	return out, err
}

// listed 是 files.txt 寫的。沒有這個檔案（例如從原始碼開的）就是空的。
func listed(root string) (out []string) {
	b, err := os.ReadFile(filepath.Join(root, listName))
	if err != nil {
		return nil
	}
	for line := range strings.Lines(string(b)) {
		if name := strings.TrimSpace(line); name != "" && filepath.IsLocal(filepath.FromSlash(name)) {
			out = append(out, name)
		}
	}
	return out
}

// undo 記下換了哪些檔案，換回來時用。
type undo struct {
	Changed []string `json:"changed"` // 換掉和刪掉的，原本的放在 backup
	Added   []string `json:"added"`
}

// swap 把 stage 的檔案放進 root，原本的先放一份到 backup。中間出錯時會自己換回來。
func swap(root, stage, backup string) (err error) {
	next, err := filesIn(stage)
	if err != nil {
		return err
	}
	before := listed(root) // 等一下 files.txt 自己也會換掉
	if err := os.RemoveAll(backup); err != nil {
		return err
	}
	if err := os.MkdirAll(backup, 0o700); err != nil {
		return err
	}
	var did undo
	defer func() {
		if err != nil {
			err = errors.Join(err, restore(root, backup))
		}
	}()
	note := func() error { // 每一步之前先寫下來，做到一半斷電也換得回來
		b, err := json.Marshal(did)
		if err != nil {
			return err
		}
		return filesys.WriteFile(filepath.Join(backup, undoName), b, 0o600)
	}
	for _, name := range next {
		if kept(name) {
			continue
		}
		from, to := at(stage, name), at(root, name)
		fresh, err := os.ReadFile(from)
		if err != nil {
			return err
		}
		old, err := os.ReadFile(to)
		switch {
		case err == nil && bytes.Equal(old, fresh): // 沒變就不要動。正在執行的 devdomain.cmd 換掉的話，cmd 會從奇怪的地方接著讀
			continue
		case err == nil:
			if err := copyFile(to, at(backup, name)); err != nil {
				return err
			}
			did.Changed = append(did.Changed, name)
		case errors.Is(err, fs.ErrNotExist):
			did.Added = append(did.Added, name)
		default:
			return err
		}
		if err := errors.Join(note(), copyFile(from, to)); err != nil {
			return lang.T("無法取代{name}：{why}", name, err)
		}
	}
	for _, name := range before {
		if kept(name) || slices.Contains(next, name) {
			continue
		}
		if _, err := os.Stat(at(root, name)); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		did.Changed = append(did.Changed, name)
		if err := errors.Join(copyFile(at(root, name), at(backup, name)), note(), os.Remove(at(root, name))); err != nil {
			return lang.T("無法取代{name}：{why}", name, err)
		}
	}
	return nil
}

// restore 把 swap 換掉的都換回來。
func restore(root, backup string) error {
	b, err := os.ReadFile(filepath.Join(backup, undoName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil // 還沒動到任何檔案
	}
	var did undo
	if err == nil {
		err = json.Unmarshal(b, &did)
	}
	if err != nil {
		return err
	}
	for _, name := range did.Changed {
		err = errors.Join(err, copyFile(at(backup, name), at(root, name)))
	}
	for _, name := range did.Added {
		if gone := os.Remove(at(root, name)); gone != nil && !errors.Is(gone, fs.ErrNotExist) {
			err = errors.Join(err, gone)
		}
	}
	return err
}

func at(root, name string) string { return filepath.Join(root, filepath.FromSlash(name)) }

func copyFile(from, to string) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	perm := fs.FileMode(0o644)
	if info, err := os.Stat(from); err == nil && runtime.GOOS != "windows" {
		perm = info.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	return filesys.WriteFile(to, b, perm)
}
