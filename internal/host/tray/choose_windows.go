package tray

import (
	"runtime"
	"syscall"
	"unsafe"

	"devdomain/lang"
)

var (
	ole32          = syscall.NewLazyDLL("ole32.dll")
	initializeCOM  = ole32.NewProc("CoInitializeEx")
	createInstance = ole32.NewProc("CoCreateInstance")
	freeMemory     = ole32.NewProc("CoTaskMemFree")
	foreground     = user32.NewProc("GetForegroundWindow")
	windowRect     = user32.NewProc("GetWindowRect")

	fileOpenDialog  = syscall.GUID{Data1: 0xdc1c5a9c, Data2: 0xe88a, Data3: 0x4dde, Data4: [8]byte{0xa5, 0xa1, 0x60, 0xf8, 0x2a, 0x20, 0xae, 0xf7}}
	iFileOpenDialog = syscall.GUID{Data1: 0xd57c7288, Data2: 0xd4ad, Data3: 0x4768, Data4: [8]byte{0xbe, 0x02, 0x9d, 0x96, 0x95, 0x32, 0xd9, 0x60}}
)

// 要用到的函式在清單裡排第幾個，照 Windows SDK 的 shobjidl_core.h。
const (
	release        = 2
	dialogShow     = 3
	setOptions     = 9
	setTitle       = 17
	getResult      = 20
	getDisplayName = 5 // IShellItem 的
)

const cancelled = syscall.Errno(0x800704c7)

// object 是 COM 的物件，開頭指到自己的函式清單。
type object struct{ methods *[32]uintptr }

//go:uintptrescapes
func (o *object) call(method int, args ...uintptr) error {
	got, _, _ := syscall.SyscallN(o.methods[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(got) < 0 {
		return syscall.Errno(uint32(got))
	}
	return nil
}

// Choose 跳出選資料夾的視窗，回答選了哪一個。取消是空白。
func Choose(title string) (folder string, err error) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread() // 結束時不放開，Go 就會把這條執行緒收掉
		sharp()
		initializeCOM.Call(0, apartment|disableDDE)
		folder, err = askFolder(title)
	}()
	<-done
	if err != nil {
		return "", lang.T("無法開啟選擇資料夾的視窗：{why}", err)
	}
	return folder, nil
}

func askFolder(title string) (string, error) {
	caption, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return "", err
	}
	const inProcess = 1
	var dialog, item *object
	if got, _, _ := createInstance.Call(uintptr(unsafe.Pointer(&fileOpenDialog)), 0, inProcess, uintptr(unsafe.Pointer(&iFileOpenDialog)), uintptr(unsafe.Pointer(&dialog))); int32(got) < 0 {
		return "", syscall.Errno(uint32(got))
	}
	defer dialog.call(release)
	const keepFolder, folders, onDisk, mustExist = 0x8, 0x20, 0x40, 0x800
	if err := dialog.call(setOptions, keepFolder|folders|onDisk|mustExist); err != nil {
		return "", err
	}
	if err := dialog.call(setTitle, uintptr(unsafe.Pointer(caption))); err != nil {
		return "", err
	}
	front, _, _ := foreground.Call()
	hidden := cover(front)
	defer destroyWindow.Call(hidden)
	if err := dialog.call(dialogShow, hidden); err == cancelled {
		return "", nil
	} else if err != nil {
		return "", err
	}
	if err := dialog.call(getResult, uintptr(unsafe.Pointer(&item))); err != nil {
		return "", err
	}
	defer item.call(release)
	const filePath, longest = 0x80058000, 1 << 15
	var name *uint16
	if err := item.call(getDisplayName, filePath, uintptr(unsafe.Pointer(&name))); err != nil {
		return "", err
	}
	defer freeMemory.Call(uintptr(unsafe.Pointer(name)))
	return syscall.UTF16ToString(unsafe.Slice(name, longest)), nil
}

// cover 在 front 的位置開一個看不見、固定在最上層的視窗。選資料夾的視窗跟著它，才不會被瀏覽器蓋住，
// 也會開在同一個螢幕。不能像詢問視窗那樣用 raise，Windows 11 會說成功，但是沒有真的放到最上層。
func cover(front uintptr) uintptr {
	const topmost, notInTaskbar, popup = 0x8, 0x80, 0x80000000
	kind, _ := syscall.UTF16PtrFromString("Static")
	at := place(front)
	w, _, _ := createWindow.Call(topmost|notInTaskbar, uintptr(unsafe.Pointer(kind)), 0, popup,
		uintptr(at.left), uintptr(at.top), uintptr(at.right-at.left), uintptr(at.bottom-at.top), 0, 0, 0, 0)
	return w
}

// place 是視窗在畫面上的位置。沒有這個視窗時都是 0。
func place(window uintptr) (at rect) {
	windowRect.Call(window, uintptr(unsafe.Pointer(&at)))
	return at
}
