package runner

import (
	"slices"
	"strings"
	"testing"
	"time"

	"devdomain/lang"
)

func (k *kit) queue(server string, turn int) Job {
	k.t.Helper()
	s := k.spec(server, "")
	s.Turn, s.Group = turn, "g"
	j, err := k.r.Queue(s, limits)
	if err != nil {
		k.t.Fatal(err)
	}
	return j
}

func (k *kit) find(server string) (Job, bool) {
	list := k.r.Jobs()
	i := slices.IndexFunc(list, func(j Job) bool { return j.Server == server })
	if i < 0 {
		return Job{}, false
	}
	return list[i], true
}

// 群組裡的 container 也在同一個清單排隊，但是不執行程式，也沒有 log。
func TestQueueWithoutProgram(t *testing.T) {
	t.Parallel()
	k := open(t)
	add := func() Job {
		t.Helper()
		j, err := k.r.Queue(Spec{Server: "db", Group: "g", Turn: 1}, limits)
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	j := add()
	k.r.Note(j.ID, lang.T("已停止"))
	if got, _ := k.find("db"); !got.Waiting || got.Run != "" || len(k.r.Latest()) != 0 {
		t.Errorf("得到 %+v", got)
	}
	k.r.GiveUp(j.ID, 0, lang.T("已停止"))
	if got, _ := k.find("db"); !got.Failed || got.Why == nil {
		t.Errorf("失敗要留著，得到 %+v", got)
	}
	k.r.Done(add().ID)
	if got, ok := k.find("db"); ok {
		t.Errorf("好了就拿掉，得到 %+v", got)
	}
	k.r.Done("nope")
	k.r.Stop(add().ID)
	if _, ok := k.find("db"); ok {
		t.Error("還在等的可以取消")
	}
}

func TestQueue(t *testing.T) {
	t.Parallel()
	k := open(t)
	j := k.queue("web", 1)
	if got, _ := k.find("web"); !got.Waiting || got.PID != 0 || got.Run == "" || got.Group != "g" || got.Turn != 1 {
		t.Errorf("排隊中的要在清單上，也有 log，得到 %+v", got)
	}
	if _, err := k.r.Queue(k.spec("web", ""), limits); err == nil {
		t.Error("已經在排隊的不能再排一次")
	}
	k.r.Free(j.ID)
	if got, _ := k.find("web"); got.Group != "" {
		t.Errorf("不再等別人，得到 %+v", got)
	}
	k.r.Note(j.ID, lang.T("等待{names}就緒", "auth"))
	if err := k.r.Run(j.ID, helper("polite"), []string{"PORT=51999"}, 51999); err != nil {
		t.Fatal(err)
	}
	until(t, "server 開好", 10*time.Second, func() bool { return strings.Contains(k.log("web"), "好了 ") })
	if got, _ := k.find("web"); got.Waiting || got.PID == 0 || got.Port != 51999 {
		t.Errorf("執行之後是 %+v", got)
	}
	text := k.log("web")
	if a, b, c := strings.Index(text, "等待 auth 就緒"), strings.Index(text, "執行 "), strings.Index(text, " 51999"); a < 0 || a > b || b > c {
		t.Errorf("log 的順序不對：\n%s", text)
	}
	if err := k.r.Run(j.ID, "echo", nil, 1); err == nil {
		t.Error("不能執行兩次")
	}
}

func TestStopWhileWaiting(t *testing.T) {
	t.Parallel()
	k := open(t)
	j := k.queue("web", 1)
	k.r.Stop(j.ID)
	if len(k.r.Jobs()) != 0 {
		t.Error("排隊中的停止之後要從清單拿掉")
	}
	if err := k.r.Run(j.ID, helper("polite"), nil, 1); err == nil {
		t.Error("停止之後不能再執行")
	}
	if text := k.log("web"); !strings.Contains(text, "已停止") {
		t.Errorf("log 要寫已停止：\n%s", text)
	}

	j = k.queue("web", 2)
	ended := make(chan error, 1)
	go func() { _, err := k.r.Do(j.ID, k.dir, helper("polite"), nil); ended <- err }()
	until(t, "準備的指令開始", 10*time.Second, func() bool { return strings.Contains(k.log("web"), "好了 ") })
	pid := pids(k.log("web"))[0]
	k.r.Stop(j.ID)
	if alive(pid) || len(k.r.Jobs()) != 0 {
		t.Error("準備途中停止，指令也要停")
	}
	select {
	case err := <-ended:
		if err == nil {
			t.Error("被停掉的要回傳錯誤，才不會繼續往下做")
		}
	case <-time.After(5 * time.Second):
		t.Error("Do 沒有回來")
	}
}

// 前一步失敗之後重試，後面的要排在新的這一次後面，不然會以為沒有人要等。
func TestRetryGoesFirst(t *testing.T) {
	t.Parallel()
	k := open(t)
	first, second := k.r.NextTurn(), k.r.NextTurn()
	auth := k.queue("auth", first)
	k.queue("api", first)
	k.queue("web", second)
	k.r.GiveUp(auth.ID, 3, nil)
	again := k.r.NextTurn()
	k.queue("auth", again)
	a, _ := k.find("auth")
	b, _ := k.find("api")
	c, _ := k.find("web")
	if !(a.Turn < b.Turn && b.Turn < c.Turn) {
		t.Errorf("auth、api、web 是第 %d、%d、%d 次", a.Turn, b.Turn, c.Turn)
	}
	if next := k.r.NextTurn(); next <= c.Turn {
		t.Errorf("下一次是 %d，不能重複", next)
	}
	k.queue("blog", again) // 沒有失敗過的不影響別人
	if d, _ := k.find("api"); d.Turn != b.Turn {
		t.Error("先後不能再變")
	}
}

func TestPreparationOutput(t *testing.T) {
	t.Parallel()
	k := open(t)
	j := k.queue("web", 1)
	k.r.Note(j.ID, lang.T("安裝套件：{command}", "npm ci"))
	latest := func() string { return k.r.Latest()[[3]string{"x", "", "web"}] }
	if got := latest(); got != "安裝套件：npm ci" {
		t.Errorf("畫面上的最新一行是 %q", got)
	}
	if code, err := k.r.Do(j.ID, k.dir, "echo added 3 packages", nil); err != nil || code != 0 {
		t.Fatal(code, err)
	}
	if got := latest(); got != "added 3 packages" {
		t.Errorf("畫面上的最新一行是 %q", got)
	}
	if err := k.r.Run(j.ID, "echo cannot start&& exit 3", nil, 1); err != nil {
		t.Fatal(err)
	}
	until(t, "失敗", 10*time.Second, func() bool { j, _ := k.find("web"); return j.Failed })
	if got, _ := k.find("web"); !slices.Equal(got.Lines, []string{"cannot start"}) {
		t.Errorf("執行失敗時只列伺服器印的，得到 %v", got.Lines)
	}

	j = k.queue("api", 2)
	if code, err := k.r.Do(j.ID, k.dir, "echo npm error&& exit 1", nil); err != nil || code != 1 {
		t.Fatal(code, err)
	}
	k.r.GiveUp(j.ID, 1, nil)
	if got, _ := k.find("api"); !got.Failed || got.Waiting || got.Code != 1 || got.Lines[len(got.Lines)-1] != "npm error" {
		t.Errorf("準備失敗時列出最後印的，得到 %+v", got)
	}
	j = k.queue("blog", 3)
	k.r.GiveUp(j.ID, 0, lang.T("原因"))
	if got, _ := k.find("blog"); !got.Failed || !slices.Equal(got.Lines, []string{"原因"}) || got.Why == nil {
		t.Errorf("得到 %+v", got)
	}
}

func TestCloseWhileWaiting(t *testing.T) {
	t.Parallel()
	k := open(t)
	j := k.queue("web", 1)
	k.r.Close()
	if len(k.r.Jobs()) != 0 || k.r.Run(j.ID, "echo", nil, 1) == nil {
		t.Error("關閉時排隊中的也要拿掉")
	}
}
