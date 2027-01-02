package events

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"devdomain/lang"
)

type kit struct {
	*Log
	t      *testing.T
	path   string
	limits Limits
	at     time.Time
}

func open(t *testing.T) *kit {
	t.Helper()
	k := &kit{t: t, path: filepath.Join(t.TempDir(), "events.jsonl"), limits: Limits{Size: 1 << 20, Keep: 3}, at: time.UnixMilli(1798235039250)}
	k.Log = Open(k.path, true, func() Limits { return k.limits })
	k.Log.now = func() time.Time { return k.at }
	return k
}

func (k *kit) add(n int) {
	k.t.Helper()
	if err := k.Add(Event{Kind: Changed, Say: lang.T("修改 {name}", n)}); err != nil {
		k.t.Fatal(err)
	}
}

// said 是讀到的，只留名稱，例如「1 2 3」。
func said(list []Event) string {
	var out []string
	for _, e := range list {
		out = append(out, strings.TrimPrefix(e.Said(lang.Source).Text, "修改 "))
	}
	return strings.Join(out, " ")
}

func (k *kit) read(after int64, limit int, oldest bool) []Event {
	k.t.Helper()
	list, err := k.Read(after, limit, oldest)
	if err != nil {
		k.t.Fatal(err)
	}
	return list
}

func TestReadAfter(t *testing.T) {
	k := open(t)
	if got := k.read(0, 10, false); len(got) != 0 {
		t.Errorf("還沒有任何事件：%v", got)
	}
	for i := range 5 {
		k.add(i + 1) // 同一毫秒發生好幾件，順序也不能亂
	}
	all := k.read(0, 10, false)
	if said(all) != "1 2 3 4 5" {
		t.Errorf("得到 %s", said(all))
	}
	if got := said(k.read(all[2].N, 10, false)); got != "4 5" {
		t.Errorf("接著讀得到 %s", got)
	}
	if got := said(k.read(0, 2, false)); got != "4 5" {
		t.Errorf("太多時留新的，得到 %s", got)
	}
	if got := said(k.read(0, 2, true)); got != "1 2" {
		t.Errorf("一段一段讀時從舊的開始，得到 %s", got)
	}
	k.at = k.at.Add(-time.Hour) // 電腦的時間往回調
	k.add(6)
	if got := said(k.read(all[4].N, 10, false)); got != "6" {
		t.Errorf("得到 %s", got)
	}
}

func TestOldFilesAreLimited(t *testing.T) {
	k := open(t)
	k.limits = Limits{Size: 2000, Keep: 2}
	for i := range 100 {
		k.add(i + 1)
	}
	files, err := filepath.Glob(filepath.Join(filepath.Dir(k.path), "events*.jsonl"))
	if err != nil || len(files) != 3 {
		t.Errorf("要有 3 個檔案，得到 %v %v", files, err)
	}
	for _, f := range files {
		if info, err := os.Stat(f); err != nil || info.Size() > 2000 {
			t.Errorf("%s 太大：%v %v", f, info.Size(), err)
		}
	}
	all := k.read(0, 1000, false)
	if len(all) < 20 || said(all[len(all)-1:]) != "100" {
		t.Fatalf("得到 %d 筆", len(all))
	}
	for i := 1; i < len(all); i++ {
		if all[i].N <= all[i-1].N {
			t.Fatal("跨過換檔也要照順序")
		}
	}
	middle := all[len(all)-30]
	if got := k.read(middle.N, 1000, false); len(got) != 29 {
		t.Errorf("接著讀要跨過換檔，得到 %d 筆", len(got))
	}
	k.limits.Keep = 1
	for i := range 40 {
		k.add(i)
	}
	if files, _ := filepath.Glob(filepath.Join(filepath.Dir(k.path), "events*.jsonl")); len(files) != 2 {
		t.Errorf("改成保留一份，多的要刪掉：%v", files)
	}
}

// 管理程式和指令會同時寫，一筆都不能少，也不能混在一起。
func TestOldFilesAreKeptForever(t *testing.T) {
	k := open(t)
	k.limits = Limits{Size: 1000}
	const all = 300
	for i := range all {
		k.add(i + 1)
	}
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(k.path), "events*.jsonl"))
	if len(files) < 20 {
		t.Fatalf("只有 %d 個檔案，測不出來", len(files))
	}
	// 一段一段從頭讀到完，每個檔案都要接得上
	var got []Event
	for after := int64(0); ; after = got[len(got)-1].N {
		part := k.read(after, 7, true)
		if len(part) == 0 {
			break
		}
		got = append(got, part...)
	}
	for i, e := range got {
		if name := said([]Event{e}); name != fmt.Sprint(i+1) {
			t.Fatalf("第 %d 筆是 %s", i+1, name)
		}
	}
	if len(got) != all {
		t.Errorf("讀到 %d 筆", len(got))
	}
	k.limits.Keep = 2
	for i := range 20 {
		k.add(all + i + 1)
	}
	if files, _ := filepath.Glob(filepath.Join(filepath.Dir(k.path), "events*.jsonl")); len(files) != 3 {
		t.Errorf("改回數字之後要有 3 個檔案，得到 %v", files)
	}
}

func TestTwoWriters(t *testing.T) {
	k := open(t)
	other := Open(k.path, true, func() Limits { return k.limits })
	var wg sync.WaitGroup
	for _, log := range []*Log{k.Log, other} {
		wg.Go(func() {
			for i := range 100 {
				if err := log.Add(Event{Kind: Changed, Say: lang.T("修改 {name}", i)}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	all := k.read(0, 1000, false)
	seen := map[int64]bool{}
	for _, e := range all {
		seen[e.N] = true
	}
	if len(all) != 200 || len(seen) != 200 {
		t.Errorf("要有 200 筆不一樣的，得到 %d 筆，%d 種編號", len(all), len(seen))
	}
}

func TestOtherLanguages(t *testing.T) {
	k := open(t)
	server := lang.T("{name}的{server}", "shop", "web")
	if err := k.Add(Event{Kind: Crashed, Bad: true, Project: "ab12", By: AI("claude-code"), Say: lang.T("{why}", errors.Join(server))}); err != nil {
		t.Fatal(err)
	}
	if err := k.Add(Event{Kind: Changed, Site: "s1", By: Web, Say: lang.T("修改 {name}", "shop.localhost")}); err != nil {
		t.Fatal(err)
	}
	all := k.read(0, 10, false)
	if e := all[1].Said(lang.English); e.Text != "Changed shop.localhost" || e.Site != "s1" || e.By != Web || e.Kind != Changed || !e.At.Equal(k.at) {
		t.Errorf("換語言也看得懂：%+v", e)
	}
	if e := all[0].Said(lang.Source); e.Text != "shop 的 web" || !e.Bad || e.Project != "ab12" {
		t.Errorf("得到 %+v", e)
	}
	for by, want := range map[string]string{Web: "網頁", Command: "指令", AI("claude-code"): "claude-code", Self: ""} {
		if got := Who(by).In(lang.Source); got != want {
			t.Errorf("%q 是 %q，要的是 %q", by, got, want)
		}
	}
}

func TestSecretsAreMasked(t *testing.T) {
	k := open(t)
	if err := k.Add(Event{Kind: Failed, Say: lang.T("{server} 啟動失敗：{why}", "shop", errors.New("DB_PASSWORD=hunter2 不對"))}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(k.path); err != nil || strings.Contains(string(b), "hunter2") {
		t.Errorf("密碼不能寫進檔案：%s %v", b, err)
	}
	if got := k.read(0, 1, false)[0].Said(lang.Source).Text; !strings.HasPrefix(got, "shop 啟動失敗：") {
		t.Errorf("得到 %s", got)
	}
}

func TestClear(t *testing.T) {
	k := open(t)
	k.limits = Limits{Size: 1000, Keep: 3}
	for i := range 40 {
		k.add(i)
	}
	last := k.read(0, 1, false)[0].N
	if err := k.Clear(Web); err != nil {
		t.Fatal(err)
	}
	left := k.read(0, 100, false)
	if len(left) != 1 || left[0].Kind != Cleared || left[0].By != Web || left[0].N <= last {
		t.Errorf("要留一筆說是誰清的，而且編號接得下去：%+v", left)
	}
}

func TestBrokenLines(t *testing.T) {
	k := open(t)
	k.add(1)
	f, err := os.OpenFile(k.path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(f, "壞掉的一行\n{\"n\":1}\n沒寫完")
	f.Close()
	k.add(2)
	if got := said(k.read(0, 10, false)); got != "1 2" {
		t.Errorf("壞掉的要跳過，得到 %q", got)
	}
}

func TestWho(t *testing.T) {
	ctx := With(context.Background(), AI("測試 工具"))
	if by := By(ctx); by != "ai:測試 工具" {
		t.Errorf("得到 %q", by)
	}
	if by := By(context.Background()); by != Self {
		t.Errorf("沒說是誰就是 DevDomain 自己：%q", by)
	}
}

func TestCannotWrite(t *testing.T) {
	l := Open(filepath.Join(t.TempDir(), "沒有這個資料夾", "events.jsonl"), false, func() Limits { return Limits{Size: 1000, Keep: 1} })
	if err := l.Add(Event{Kind: App, Say: lang.T("修改 {name}", 1)}); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("寫不進去要說：%v", err)
	}
}
