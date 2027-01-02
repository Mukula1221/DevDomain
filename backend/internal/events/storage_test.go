package events

import (
	"runtime"
	"testing"
	"time"

	"devdomain/internal/storage"
)

func TestCutByTime(t *testing.T) {
	k := open(t)
	k.shared = runtime.GOOS != "windows" // Windows 上只有背景程式自己寫，不用跟別人共用
	if used, oldest, err := k.Used(); used != 0 || !oldest.IsZero() || err != nil {
		t.Errorf("還沒有事件時得到 %d %v %v", used, oldest, err)
	}
	k.limits = Limits{Size: 1000}
	began := k.at
	for i := range 60 { // 一分鐘一件，分在好幾個檔案
		k.add(i + 1)
		k.at = k.at.Add(time.Minute)
	}
	if k.olds() < 3 {
		t.Fatal("要分在好幾個檔案才測得出來")
	}
	moment := began.Add(40 * time.Minute)
	asked, err := k.Cut(moment, false, Web)
	if err != nil || asked.Count != 40 || asked.Bytes == 0 || len(k.read(0, 100, false)) != 60 {
		t.Fatalf("先問得到 %+v %v", asked, err)
	}
	if done, err := k.Cut(moment, true, Web); err != nil || done != asked {
		t.Fatalf("清掉 %+v，先問的是 %+v，%v", done, asked, err)
	}
	left := k.read(0, 100, false)
	if len(left) != 21 || said(left[:2]) != "41 42" || left[20].Kind != Cleared || left[20].By != Web {
		t.Errorf("剩 %d 筆：%s", len(left), said(left))
	}
	if _, oldest, err := k.Used(); err != nil || !oldest.Equal(moment) {
		t.Errorf("最舊的是 %v，%v", oldest, err)
	}
	if got := k.read(left[19].N, 10, false); len(got) != 1 {
		t.Errorf("編號要接得下去，得到 %d 筆", len(got))
	}
	if again, err := k.Cut(moment, true, Web); err != nil || again != (storage.Cut{}) || len(k.read(0, 100, false)) != 21 {
		t.Errorf("沒有要清的就不用記：%+v %v", again, err)
	}
	if done, err := k.Cut(time.Time{}, true, Command); err != nil || done.Count != 21 || len(k.read(0, 100, false)) != 1 {
		t.Errorf("全部清掉得到 %+v %v", done, err)
	}
}
