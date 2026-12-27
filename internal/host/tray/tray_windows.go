package tray

import (
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"devdomain/internal/host/scan"
)

// 從 web/public/icon.svg 轉出來的，logo 改了要重做。
//
//go:embed icon.ico
var logo []byte

const (
	wmDestroy     = 0x0002
	wmClose       = 0x0010
	wmContextMenu = 0x007b
	wmTimer       = 0x0113
	fromIcon      = 0x8001 // 圖示被點了，或通知有動靜
	newNotice     = 0x8002

	ninSelect        = 0x0400
	ninKeySelect     = 0x0401
	ninNoticeHide    = 0x0403
	ninNoticeTimeout = 0x0404
	ninNoticeClick   = 0x0405

	nimAdd        = 0
	nimModify     = 1
	nimDelete     = 2
	nimSetVersion = 4

	nifMessage = 0x01
	nifIcon    = 0x02
	nifTip     = 0x04
	nifInfo    = 0x10
	nifShowTip = 0x80

	niifUser      = 0x04
	niifLargeIcon = 0x20

	retryTimer  = 1
	noticeTimer = 2
)

var (
	user32  = syscall.NewLazyDLL("user32.dll")
	shell32 = syscall.NewLazyDLL("shell32.dll")
	kernel  = syscall.NewLazyDLL("kernel32.dll")

	registerClass     = user32.NewProc("RegisterClassExW")
	createWindow      = user32.NewProc("CreateWindowExW")
	destroyWindow     = user32.NewProc("DestroyWindow")
	defaultProcedure  = user32.NewProc("DefWindowProcW")
	getMessage        = user32.NewProc("GetMessageW")
	dispatchMessage   = user32.NewProc("DispatchMessageW")
	postMessage       = user32.NewProc("PostMessageW")
	postQuit          = user32.NewProc("PostQuitMessage")
	registerMessage   = user32.NewProc("RegisterWindowMessageW")
	allowMessage      = user32.NewProc("ChangeWindowMessageFilterEx")
	setTimer          = user32.NewProc("SetTimer")
	killTimer         = user32.NewProc("KillTimer")
	endMenu           = user32.NewProc("EndMenu")
	createIcon        = user32.NewProc("CreateIconFromResourceEx")
	destroyIcon       = user32.NewProc("DestroyIcon")
	activeWindow      = user32.NewProc("GetActiveWindow")
	setWindowPos      = user32.NewProc("SetWindowPos")
	messageBox        = user32.NewProc("MessageBoxW")
	systemParameters  = user32.NewProc("SystemParametersInfoW")
	doubleClickTime   = user32.NewProc("GetDoubleClickTime")
	setThreadDPI      = user32.NewProc("SetThreadDpiAwarenessContext")
	dpiOfWindow       = user32.NewProc("GetDpiForWindow")
	metricsForDPI     = user32.NewProc("GetSystemMetricsForDpi")
	shellNotifyIcon   = shell32.NewProc("Shell_NotifyIconW")
	shellExecute      = shell32.NewProc("ShellExecuteW")
	getModuleHandle   = kernel.NewProc("GetModuleHandleW")
	getProcAddress    = kernel.NewProc("GetProcAddress")
	uxtheme           = syscall.NewLazyDLL(scan.SystemFile("uxtheme.dll"))
	errAlreadyExists  = syscall.Errno(1410)
	perMonitorAware   = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2，也就是 -4
	defaultNoticeTime = 5 * time.Second
)

type windowClass struct {
	size, style                        uint32
	procedure                          uintptr
	classExtra, windowExtra            int32
	instance, icon, cursor, background uintptr
	menu, name                         *uint16
	smallIcon                          uintptr
}

type message struct {
	window         uintptr
	message        uint32
	wParam, lParam uintptr
	time           uint32
	x, y           int32
	private        uint32
}

type iconData struct {
	size        uint32
	window      uintptr
	id          uint32
	flags       uint32
	callback    uint32
	icon        uintptr
	tip         [128]uint16
	state, mask uint32
	info        [256]uint16
	version     uint32
	infoTitle   [64]uint16
	infoFlags   uint32
	guid        [4]uint32
	noticeIcon  uintptr
}

// 測試時會換掉，圖示和清單才不會真的出現在使用者的畫面上。
var (
	tell = func(action uintptr, d *iconData) bool {
		ok, _, _ := shellNotifyIcon.Call(action, uintptr(unsafe.Pointer(d)))
		return ok != 0
	}
	choose = trackMenu
	// 這麼快就說通知結束的，說的是上一則。Windows 11 同一則會說兩次
	echo = time.Second
)

type notice struct {
	title, text string
	click       func()
}

// Tray 是放在右下角的圖示。
type Tray struct {
	tip     string
	items   func() []Item
	primary func() func()
	window  uintptr
	small   uintptr // 工作列上的圖示
	large   uintptr // 通知裡的圖示
	restart uint32  // 工作列重新建立時收到的訊息
	retries int
	open    bool      // 清單開著
	did     time.Time // 上次做 primary 的時間
	showing bool      // 有通知還在畫面上
	shown   time.Time
	last    notice
	done    chan struct{}

	mu      sync.Mutex
	waiting []notice
}

var trays sync.Map // 視窗 → *Tray

var procedure = sync.OnceValue(func() uintptr {
	return syscall.NewCallback(func(window, message, wParam, lParam uintptr) uintptr {
		if t, ok := trays.Load(window); ok && t.(*Tray).handle(uint32(message), wParam, lParam) {
			return 0
		}
		result, _, _ := defaultProcedure.Call(window, message, wParam, lParam)
		return result
	})
})

// New 準備一個圖示，要 Show 才會出現。右鍵跳出 items，左鍵做 primary 回傳的事，回傳 nil 就一樣跳清單。
// 兩個都在點下去的時候才呼叫，看到的才是當時的狀態。
func New(tip string, items func() []Item, primary func() func()) *Tray {
	return &Tray{tip: tip, items: items, primary: primary, done: make(chan struct{})}
}

// Show 把圖示放到右下角。工作列還沒準備好時會回傳錯誤，之後會自己再試。
func (t *Tray) Show() error {
	started := make(chan error, 1)
	go func() {
		defer close(t.done)
		runtime.LockOSThread() // 視窗的訊息只有建立它的執行緒收得到。結束時不放開，Go 就會把執行緒收掉
		sharp()
		if err := t.create(); err != nil {
			started <- err
			return
		}
		defer trays.Delete(t.window)
		if t.add() {
			started <- nil
		} else {
			started <- errors.New("工作列還沒準備好，等一下會再試")
		}
		var m message
		for {
			if more, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(more) <= 0 {
				return
			}
			dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	return <-started
}

// sharp 讓這條執行緒畫出來的東西，在放大過的螢幕上不會模糊。
func sharp() { setThreadDPI.Call(perMonitorAware) }

func (t *Tray) create() error {
	module, _, _ := getModuleHandle.Call(0)
	name, _ := syscall.UTF16PtrFromString("DevDomain")
	class := windowClass{procedure: procedure(), instance: module, name: name}
	class.size = uint32(unsafe.Sizeof(class))
	if ok, _, err := registerClass.Call(uintptr(unsafe.Pointer(&class))); ok == 0 && err != errAlreadyExists {
		return fmt.Errorf("右下角的圖示開不起來：%w", err)
	}
	// 不能用只收訊息的視窗，那種收不到工作列重新建立的通知
	window, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), 0, 0, 0, 0, 0, 0, 0, module, 0)
	if window == 0 {
		return fmt.Errorf("右下角的圖示開不起來：%w", err)
	}
	t.window = window
	text, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	restart, _, _ := registerMessage.Call(uintptr(unsafe.Pointer(text)))
	t.restart = uint32(restart)
	for _, m := range []uintptr{fromIcon, restart} { // 用系統管理員身分執行時，工作列送來的訊息預設會被擋掉
		allowMessage.Call(window, m, 1, 0)
	}
	trays.Store(window, t)
	return nil
}

func (t *Tray) data(flags uint32) *iconData {
	d := &iconData{window: t.window, id: 1, flags: flags, callback: fromIcon, icon: t.small, noticeIcon: t.large}
	d.size = uint32(unsafe.Sizeof(*d))
	write(d.tip[:], t.tip)
	return d
}

// write 放不下的就截掉，不會切在一個字的中間。
func write(to []uint16, text string) {
	n := 0
	for _, r := range text {
		size := 1
		if r > 0xffff {
			size = 2
		}
		if n+size >= len(to) {
			break
		}
		n += copy(to[n:], syscall.StringToUTF16(string(r))[:size])
	}
}

// add 放上圖示。放大比例改了也會走到這裡，圖示要重新載入。
func (t *Tray) add() bool {
	const smallWidth, largeWidth = 49, 11
	dpi, _, _ := dpiOfWindow.Call(t.window)
	oldSmall, oldLarge := t.small, t.large
	t.small, t.large = load(smallWidth, dpi), load(largeWidth, dpi)
	d := t.data(nifMessage | nifIcon | nifTip | nifShowTip)
	ok := tell(nimAdd, d) || tell(nimModify, d) // 已經在上面的話，加不進去，要用改的
	for _, icon := range []uintptr{oldSmall, oldLarge} {
		if icon != 0 {
			destroyIcon.Call(icon)
		}
	}
	if !ok {
		if t.retries++; t.retries <= 30 {
			setTimer.Call(t.window, retryTimer, 2000, 0)
		}
		return false
	}
	t.retries = 0
	d.version = 4
	tell(nimSetVersion, d)
	return true
}

// load 從 icon.ico 挑出大小最接近的。
func load(metric, dpi uintptr) uintptr {
	width, _, _ := metricsForDPI.Call(metric, dpi)
	var best []byte
	for i := range int(binary.LittleEndian.Uint16(logo[4:])) { // 從小排到大
		if best = logo[6+16*i:]; uintptr(best[0]) >= width {
			break
		}
	}
	size, at := binary.LittleEndian.Uint32(best[8:]), binary.LittleEndian.Uint32(best[12:])
	icon, _, _ := createIcon.Call(uintptr(unsafe.Pointer(&logo[at])), uintptr(size), 1, 0x00030000, width, width, 0)
	return icon
}

func (t *Tray) handle(message uint32, wParam, lParam uintptr) bool {
	switch message {
	case fromIcon:
		switch lParam & 0xffff {
		case ninSelect, ninKeySelect:
			if do := t.primary(); do == nil {
				t.popUp(int32(int16(wParam)), int32(int16(wParam>>16)))
			} else if time.Since(t.did) > again() { // 連點兩下，或按 Enter 時，會連續收到兩次
				t.did = time.Now()
				go do()
			}
		case wmContextMenu:
			t.popUp(int32(int16(wParam)), int32(int16(wParam>>16)))
		case ninNoticeClick:
			click := t.last.click
			t.ended()
			if click != nil {
				go click()
			}
		case ninNoticeHide, ninNoticeTimeout:
			if time.Since(t.shown) > echo {
				t.ended()
			}
		}
	case newNotice:
		t.next()
	case wmTimer:
		killTimer.Call(t.window, wParam)
		if wParam == retryTimer {
			t.add()
		} else {
			t.ended()
		}
	case t.restart:
		t.add()
	case wmClose:
		endMenu.Call()
		destroyWindow.Call(t.window)
	case wmDestroy:
		tell(nimDelete, t.data(0))
		postQuit.Call(0)
	default:
		return false
	}
	return true
}

// again 是連點兩下最久隔多久，使用者可以在 Windows 的滑鼠設定改。
func again() time.Duration {
	ms, _, _ := doubleClickTime.Call()
	return time.Duration(ms) * time.Millisecond
}

func (t *Tray) popUp(x, y int32) {
	if t.open { // 按 Enter 時會連續收到兩次
		return
	}
	t.open = true
	defer func() { t.open = false }()
	m := build(t.items(), t.window)
	defer m.destroy()
	if do := m.actions[choose(m.handle, t.window, x, y)]; do != nil {
		go do()
	}
}

// Notify 在右下角跳出通知，點下去會呼叫 click。一次只出現一則，才知道點的是哪一則。
func (t *Tray) Notify(title, text string, click func()) {
	if t.window == 0 { // 沒有放上去
		return
	}
	t.mu.Lock()
	t.waiting = append(t.waiting, notice{title, text, click})
	t.mu.Unlock()
	postMessage.Call(t.window, newNotice, 0, 0)
}

func (t *Tray) next() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.showing || len(t.waiting) == 0 {
		return
	}
	t.last, t.waiting = t.waiting[0], t.waiting[1:]
	d := t.data(nifInfo)
	d.infoFlags = niifUser | niifLargeIcon
	write(d.infoTitle[:], t.last.title)
	write(d.info[:], t.last.text)
	t.showing, t.shown = tell(nimModify, d), time.Now()
	// 使用者開了勿擾模式時，不會說通知什麼時候結束
	setTimer.Call(t.window, noticeTimer, uintptr((noticeTime()+3*time.Second)/time.Millisecond), 0)
}

// noticeTime 是使用者設定的通知停留時間。
func noticeTime() time.Duration {
	const getMessageDuration = 0x2016
	var seconds uint32
	if ok, _, _ := systemParameters.Call(getMessageDuration, 0, uintptr(unsafe.Pointer(&seconds)), 0); ok == 0 {
		return defaultNoticeTime
	}
	return time.Duration(seconds) * time.Second
}

func (t *Tray) ended() {
	killTimer.Call(t.window, noticeTimer)
	t.showing = false
	t.next()
}

// Ask 跳出視窗問要不要繼續。
func (t *Tray) Ask(title, text string) bool {
	if t.window == 0 {
		return false
	}
	answer := make(chan bool)
	go func() {
		runtime.LockOSThread()
		sharp()
		const okCancel, question, foreground = 0x1, 0x20, 0x10000
		caption, _ := syscall.UTF16PtrFromString(title)
		body, _ := syscall.UTF16PtrFromString(text)
		setTimer.Call(0, 0, 10, raise())
		got, _, _ := messageBox.Call(0, uintptr(unsafe.Pointer(body)), uintptr(unsafe.Pointer(caption)), okCancel|question|foreground)
		answer <- got == 1
	}()
	return <-answer
}

// raise 把詢問視窗放到最上面，不然被別的視窗蓋住時，看起來就像按了沒反應。
// 不能用 MB_TOPMOST。程式不在前景時，新版的 Windows 11 會忽略。
var raise = sync.OnceValue(func() uintptr {
	return syscall.NewCallback(func(_, _, timer, _ uintptr) uintptr {
		box, _, _ := activeWindow.Call()
		if box == 0 { // 視窗還沒出現，等下一次
			return 0
		}
		killTimer.Call(0, timer)
		const topmost, noSize, noMove = ^uintptr(0), 0x1, 0x2
		setWindowPos.Call(box, topmost, 0, 0, 0, 0, noSize|noMove)
		return 0
	})
})

// Close 拿掉圖示。
func (t *Tray) Close() {
	if t.window == 0 {
		return
	}
	postMessage.Call(t.window, wmClose, 0, 0)
	select {
	case <-t.done:
	case <-time.After(2 * time.Second): // 檔案總管卡住時不用陪它等
	}
}
