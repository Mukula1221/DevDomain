// Package prepare 找出新的分支少了哪些 git 沒有收的檔案，從主資料夾複製過去。
package prepare

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"devdomain/internal/host/project"
	"devdomain/internal/host/sdk"
	"devdomain/lang"
)

// ErrNoGit 是這台電腦找不到 git。
var ErrNoGit = lang.T("找不到 git")

// TooBig 是要複製的檔案總共太大。
type TooBig struct{ Size, Limit int64 }

func (e TooBig) Error() string { return e.In(lang.Source) }
func (e TooBig) In(c lang.Code) string {
	const mb = 1_000_000
	return lang.T("要複製的檔案共 {size}MB，超過上限 {limit}MB", (e.Size+mb-1)/mb, e.Limit/mb).In(c)
}

// IncludeFile 是 Claude Code 用的，由專案列出要複製到新 worktree 的檔案。
const IncludeFile = ".worktreeinclude"

// Files 是主資料夾裡符合 patterns、分支還沒有，而且兩邊的 git 都忽略的檔案。路徑相對於專案，用 / 分隔。
// patterns 的寫法跟 .gitignore 一樣，專案有 .worktreeinclude 時一起算。
func Files(ctx context.Context, env []string, main, root string, patterns []string) ([]string, error) {
	args := []string{"ls-files", "-z", "--others", "--ignored"}
	if _, err := os.Stat(filepath.Join(main, IncludeFile)); err == nil {
		args = append(args, "--exclude-from="+IncludeFile)
	} else if len(patterns) == 0 {
		return nil, nil
	}
	for _, p := range patterns {
		args = append(args, "--exclude="+p)
	}
	found, err := git(ctx, env, main, nil, append(append(args, "--"), leaveOut()...)...)
	if err != nil {
		return nil, err
	}
	found = slices.DeleteFunc(found, func(name string) bool {
		info, err := os.Lstat(filepath.Join(main, filepath.FromSlash(name)))
		if err != nil || !info.Mode().IsRegular() { // 捷徑可能指到別的程式的檔案
			return true
		}
		_, err = os.Lstat(filepath.Join(root, filepath.FromSlash(name)))
		return err == nil
	})
	for _, folder := range []string{main, root} { // 分支的也要問，不然複製過去之後可能被 commit
		if found, err = ignored(ctx, env, folder, found); err != nil {
			return nil, err
		}
	}
	return found, nil
}

// leaveOut 是不複製的資料夾，裡面的東西會自己產生。
func leaveOut() []string {
	out := []string{"."}
	for _, name := range project.SkipFolders {
		out = append(out, ":(exclude,glob)**/"+name+"/**")
	}
	return out
}

// ignored 留下這個資料夾的 git 會忽略的。
func ignored(ctx context.Context, env []string, folder string, names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, nil
	}
	out, err := git(ctx, env, folder, []byte(strings.Join(names, "\x00")+"\x00"), "check-ignore", "-z", "--stdin")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 { // 一個都沒有忽略
		return nil, nil
	}
	return out, err
}

// Ignored 列出主資料夾裡 git 沒有收的，給使用者挑。整個資料夾都沒有收的只列資料夾，後面有 /。
func Ignored(ctx context.Context, env []string, main string) ([]string, error) {
	found, err := git(ctx, env, main, nil, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
	if err != nil {
		return nil, err
	}
	out := slices.DeleteFunc(found, func(name string) bool {
		folder := path.Dir(name)
		if strings.HasSuffix(name, "/") {
			folder = strings.TrimSuffix(name, "/")
		}
		return slices.ContainsFunc(strings.Split(folder, "/"), func(part string) bool {
			return (strings.HasPrefix(part, ".") && part != ".") || slices.Contains(project.SkipFolders, part)
		})
	})
	slices.Sort(out)
	// 裡面剛好都是沒有收的檔案時，git 會連資料夾一起列，留檔案就好
	return slices.DeleteFunc(slices.Clone(out), func(name string) bool {
		return strings.HasSuffix(name, "/") && slices.ContainsFunc(out, func(x string) bool { return x != name && strings.HasPrefix(x, name) })
	}), nil
}

// git 執行一次 git，拆開用 \0 分隔的結果。
func git(ctx context.Context, env []string, folder string, in []byte, args ...string) ([]string, error) {
	program := sdk.Which(env, "git") // 不能用 exec.LookPath，它看的是 devdomain-host 自己的 PATH，可能是裝 git 之前的
	if program == "" {
		return nil, ErrNoGit
	}
	// 資料夾的擁有者是別人時 git 不肯讀，這一次先允許。使用者已經選了這個專案，也會執行裡面的指令。
	// 背景監看開著的話，git 會留下一個佔住資料夾的程式
	cmd := exec.CommandContext(ctx, program, append([]string{"-c", "safe.directory=" + filepath.ToSlash(folder), "-c", "core.fsmonitor=false"}, args...)...)
	cmd.Dir, cmd.Env, cmd.Stdin = folder, env, bytes.NewReader(in)
	hide(cmd)
	var failed bytes.Buffer
	cmd.Stderr = &failed
	out, err := cmd.Output()
	if err != nil {
		if text := strings.TrimSpace(failed.String()); text != "" {
			return nil, lang.T("git 無法讀取{folder}：{why}", folder, text)
		}
		return nil, err
	}
	names := strings.Split(string(out), "\x00")
	return slices.DeleteFunc(names, func(name string) bool { return name == "" }), nil
}

// Copy 把主資料夾的這些檔案複製到分支，已經有的不動。總共超過 limit 時一個都不複製。
func Copy(main, root string, files []string, limit int64) error {
	var total int64
	for _, name := range files {
		if !filepath.IsLocal(filepath.FromSlash(name)) {
			return lang.T("{name}不是專案裡的檔案", name)
		}
		info, err := os.Stat(filepath.Join(main, filepath.FromSlash(name)))
		if err != nil {
			return err
		}
		total += info.Size()
	}
	if total > limit {
		return TooBig{total, limit}
	}
	// 用 os.Root 寫，分支裡的資料夾就算是指到外面的捷徑，也寫不出去
	inside, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer inside.Close()
	for _, name := range files {
		if err := copyOne(filepath.Join(main, filepath.FromSlash(name)), inside, filepath.FromSlash(name)); err != nil {
			return lang.T("無法複製{name}：{why}", name, err)
		}
	}
	return nil
}

func copyOne(from string, inside *os.Root, name string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if err := inside.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	out, err := inside.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Close()); err != nil {
		inside.Remove(name) // 只有一半的檔案下次會被當成已經有了
	}
	return err
}

// Tracked 是 git 收過這個資料夾裡的東西，任何一個分支都算。切換分支時資料夾會暫時不見，這種之後還會回來。
func Tracked(ctx context.Context, env []string, main, folder string) (bool, error) {
	if len(project.Copies(main)) == 0 { // 沒有用 git
		return false, nil
	}
	out, err := git(ctx, env, main, nil, "--literal-pathspecs", "log", "--all", "-1", "-z", "--format=%H", "--", folder)
	return len(out) > 0, err
}
