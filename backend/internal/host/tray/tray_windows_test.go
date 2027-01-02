package tray

import (
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

var (
	sendMessage   = user32.NewProc("SendMessageW")
	isWindow      = user32.NewProc("IsWindow")
	isVisible     = user32.NewProc("IsWindowVisible")
	windowLong    = user32.NewProc("GetWindowLongPtrW")
	menuString    = user32.NewProc("GetMenuStringW")
	menuState     = user32.NewProc("GetMenuState")
	menuItemCount = user32.NewProc("GetMenuItemCount")
)

// desk 代替真的工作列，圖示和清單都不會出現在畫面上。
type desk struct {
	t  *testing.T
	mu sync.Mutex
	// 工作列收到的事，和跳出的通知
	told    []uintptr
	notices []string
	refuse  bool
	menus   int
	pick    func(menu uintptr) uint32
}

func (d *desk) seen() []uintptr  { d.mu.Lock(); defer d.mu.Unlock(); return slices.Clone(d.told) }
func (d *desk) popped() []string { d.mu.Lock(); defer d.mu.Unlock(); return slices.Clone(d.notices) }

func (d *desk) until(what string, ok func() bool) {
	d.t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	d.t.Fatalf("等不到%s", what)
}

func setUp(t *testing.T, items func() []Item) (*desk, *Tray) {
	t.Helper()
	return setUpWith(t, items, func() func() { return nil })
}

func setUpWith(t *testing.T, items func() []Item, primary func() func()) (*desk, *Tray) {
	t.Helper()
	d := &desk{t: t, pick: func(uintptr) uint32 { return 0 }}
	oldTell, oldChoose, oldEcho := tell, choose, echo
	tell = func(action uintptr, data *iconData) bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.told = append(d.told, action)
		if data.flags&nifInfo != 0 {
			d.notices = append(d.notices, syscall.UTF16ToString(data.infoTitle[:])+"："+syscall.UTF16ToString(data.info[:]))
		}
		return !d.refuse
	}
	choose = func(menu, _ uintptr, _, _ int32) uint32 { d.menus++; return d.pick(menu) }
	echo = 30 * time.Millisecond
	tray := New("DevDomain", items, primary)
	if err := tray.Show(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tray.Close(); tell, choose, echo = oldTell, oldChoose, oldEcho })
	return d, tray
}

func (t *Tray) event(code uintptr) { sendMessage.Call(t.window, fromIcon, 100<<16|100, 1<<16|code) }

func TestClick(t *testing.T) {
	did := make(chan string, 1)
	d, tray := setUp(t, func() []Item {
		return []Item{{Text: "看"}, {}, {Text: "開啟", Do: func() { did <- "開啟" }}, {Text: "更多", More: []Item{{Text: "blog", Do: func() { did <- "blog" }}}}}
	})
	for _, c := range []struct {
		event uintptr
		pick  uint32
		want  string
	}{{ninSelect, 1, "開啟"}, {wmContextMenu, 2, "blog"}, {ninKeySelect, 1, "開啟"}} {
		d.pick = func(uintptr) uint32 { return c.pick }
		tray.event(c.event)
		select {
		case got := <-did:
			if got != c.want {
				t.Errorf("%#x 選第 %d 個，做了 %s，要的是 %s", c.event, c.pick, got, c.want)
			}
		case <-time.After(time.Second):
			t.Errorf("%#x 沒有反應", c.event)
		}
	}
	d.pick = func(uintptr) uint32 { return 0 } // 點別的地方，沒有選
	tray.event(ninSelect)
	tray.event(0x0201) // 滑鼠按下去，還沒放開
	select {
	case got := <-did:
		t.Errorf("沒有選，卻做了 %s", got)
	case <-time.After(50 * time.Millisecond):
	}
	if d.menus != 4 {
		t.Errorf("清單跳了 %d 次，要的是 4 次", d.menus)
	}
}

// 左鍵直接做最常用的事，右鍵才跳清單。
func TestPrimary(t *testing.T) {
	did := make(chan string, 9)
	var primary func()
	d, tray := setUpWith(t, func() []Item { return []Item{{Text: "開啟", Do: func() { did <- "清單" }}} }, func() func() { return primary })
	d.pick = func(uintptr) uint32 { return 1 }
	expect := func(what string, want ...string) {
		t.Helper()
		time.Sleep(50 * time.Millisecond)
		var got []string
		for len(did) > 0 {
			got = append(got, <-did)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s：做了 %v，要的是 %v", what, got, want)
		}
	}
	primary = func() { did <- "網頁" }
	tray.event(ninSelect)
	expect("左鍵", "網頁")
	tray.event(ninSelect)
	expect("連點的第二下")
	time.Sleep(again())
	tray.event(ninKeySelect)
	tray.event(ninKeySelect) // 按 Enter 時會連續收到兩次
	expect("Enter", "網頁")
	tray.event(wmContextMenu)
	expect("右鍵", "清單")
	primary = nil // 沒有網頁可以打開
	tray.event(ninSelect)
	expect("沒有網頁時的左鍵", "清單")
}

// 按 Enter 時會連續收到兩次，第二次在清單還開著的時候來。
func TestOneMenu(t *testing.T) {
	d, tray := setUp(t, func() []Item { return []Item{{Text: "開啟", Do: func() {}}} })
	d.pick = func(uintptr) uint32 { tray.event(ninKeySelect); return 0 }
	tray.event(ninKeySelect)
	if d.menus != 1 {
		t.Errorf("清單跳了 %d 次", d.menus)
	}
	d.pick = func(uintptr) uint32 { return 0 }
	if tray.event(ninKeySelect); d.menus != 2 {
		t.Error("關掉之後要能再打開")
	}
}

func TestTaskbarRestart(t *testing.T) {
	d, tray := setUp(t, func() []Item { return nil })
	if got := d.seen(); !slices.Equal(got, []uintptr{nimAdd, nimSetVersion}) {
		t.Fatalf("一開始做了 %v", got)
	}
	sendMessage.Call(tray.window, uintptr(tray.restart), 0, 0)
	if got := d.seen(); !slices.Equal(got[2:], []uintptr{nimAdd, nimSetVersion}) {
		t.Errorf("工作列重開之後做了 %v", got[2:])
	}
	// 工作列還沒準備好，等一下會再試
	d.mu.Lock()
	d.refuse = true
	d.mu.Unlock()
	sendMessage.Call(tray.window, uintptr(tray.restart), 0, 0)
	d.mu.Lock()
	d.refuse, d.told = false, nil
	d.mu.Unlock()
	d.until("重試", func() bool { return slices.Contains(d.seen(), nimSetVersion) })
}

func TestNotices(t *testing.T) {
	did := make(chan string, 3)
	d, tray := setUp(t, func() []Item { return nil })
	for _, name := range []string{"shop", "search", "blog"} {
		tray.Notify(name+" 已就緒", "點選以開啟", func() { did <- name })
	}
	d.until("第一則", func() bool { return len(d.popped()) > 0 })
	time.Sleep(2 * echo)
	if got := d.popped(); !slices.Equal(got, []string{"shop 已就緒：點選以開啟"}) {
		t.Fatalf("一次只能出現一則，得到 %v", got)
	}
	tray.event(ninNoticeTimeout)
	tray.event(ninNoticeTimeout) // Windows 11 會說兩次
	if got := d.popped(); len(got) != 2 {
		t.Fatalf("第一則結束，要換第二則，得到 %v", got)
	}
	tray.event(ninNoticeClick)
	tray.event(ninNoticeHide) // 點了之後，那一則也會消失
	if got := <-did; got != "search" {
		t.Errorf("點的是第二則，卻做了 %s", got)
	}
	if got := d.popped(); len(got) != 3 || !strings.HasPrefix(got[2], "blog") {
		t.Errorf("第二則點掉了，要換第三則，得到 %v", got)
	}
	time.Sleep(2 * echo)
	tray.event(ninNoticeTimeout)
	tray.event(ninNoticeClick) // 收進通知中心之後才點
	if got := <-did; got != "blog" {
		t.Errorf("從通知中心點的是最後一則，卻做了 %s", got)
	}
}

func TestLongNotice(t *testing.T) {
	d, tray := setUp(t, func() []Item { return nil })
	tray.Notify(strings.Repeat("長", 100), strings.Repeat("a", 254)+"😀", nil)
	d.until("通知", func() bool { return len(d.popped()) > 0 })
	if got := d.popped()[0]; got != strings.Repeat("長", 63)+"："+strings.Repeat("a", 254) {
		t.Errorf("太長要截掉，不能切在字的中間，得到 %q", got)
	}
}

func TestMenuText(t *testing.T) {
	_, tray := setUp(t, func() []Item { return nil })
	m := build([]Item{
		{Text: "執行中的專案"}, {Text: "notes", Detail: "R&D", Icon: Globe, Do: func() {}}, {}, {Text: "啟動專案", Icon: Play, More: []Item{{Text: "blog", Do: func() {}}}},
	}, tray.window)
	defer m.destroy()
	const byPosition, disabled, separator, popup = 0x400, 0x3, 0x800, 0x10
	for i, want := range []struct {
		text  string
		state uintptr
	}{{"執行中的專案", disabled}, {"notes\tR&&D", 0}, {"", separator | disabled}, {"啟動專案", popup}} {
		var text [64]uint16
		menuString.Call(m.handle, uintptr(i), uintptr(unsafe.Pointer(&text)), 64, byPosition)
		state, _, _ := menuState.Call(m.handle, uintptr(i), byPosition)
		if got := syscall.UTF16ToString(text[:]); got != want.text || state&(disabled|separator|popup) != want.state {
			t.Errorf("第 %d 行得到 %q %#x，要的是 %q %#x", i, got, state, want.text, want.state)
		}
	}
	if n, _, _ := menuItemCount.Call(m.handle); n != 4 || len(m.bitmaps) != 2 {
		t.Errorf("有 %d 行、%d 個圖示", n, len(m.bitmaps))
	}
}

func TestClose(t *testing.T) {
	d, tray := setUp(t, func() []Item { return []Item{{Text: "開啟", Do: func() {}}} })
	tray.Close()
	if got := d.seen(); got[len(got)-1] != nimDelete {
		t.Errorf("圖示沒有拿掉：%v", got)
	}
	if alive, _, _ := isWindow.Call(tray.window); alive != 0 {
		t.Error("視窗還在")
	}
	tray.Close() // 再關一次也沒關係

	none := New("DevDomain", nil, nil) // 沒有放上去時，其他功能照常
	none.Notify("a", "b", nil)
	none.Close()
	if none.Ask("a", "b") {
		t.Error("沒有圖示時不能當成同意")
	}
}

// 選資料夾的視窗會跟著 cover 開的那個，它不在最上層的話，就會被瀏覽器蓋住。
func TestCover(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const popup, extended, topmost = 0x80000000, ^uintptr(19), 0x8
	kind, _ := syscall.UTF16PtrFromString("Static")
	browser, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(kind)), 0, popup, 300, 200, 640, 480, 0, 0, 0, 0)
	defer destroyWindow.Call(browser)
	hidden := cover(browser)
	defer destroyWindow.Call(hidden)
	dialog, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(kind)), 0, popup, 0, 0, 10, 10, hidden, 0, 0, 0)
	defer destroyWindow.Call(dialog)
	if style, _, _ := windowLong.Call(dialog, extended); style&topmost == 0 {
		t.Error("沒有跟著固定在最上層")
	}
	if got, want := place(hidden), place(browser); got != want {
		t.Errorf("要跟瀏覽器在同一個位置，才會開在同一個螢幕，得到 %v，要是 %v", got, want)
	}
	if shown, _, _ := isVisible.Call(hidden); shown != 0 {
		t.Error("畫面上會多一個空的視窗")
	}
}
