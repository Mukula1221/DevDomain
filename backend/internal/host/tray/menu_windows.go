package tray

import (
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	gdi32 = syscall.NewLazyDLL("gdi32.dll")

	createPopupMenu  = user32.NewProc("CreatePopupMenu")
	destroyMenu      = user32.NewProc("DestroyMenu")
	setMenuInfo      = user32.NewProc("SetMenuInfo")
	insertMenuItem   = user32.NewProc("InsertMenuItemW")
	trackPopupMenu   = user32.NewProc("TrackPopupMenuEx")
	setForeground    = user32.NewProc("SetForegroundWindow")
	systemColor      = user32.NewProc("GetSysColor")
	drawText         = user32.NewProc("DrawTextW")
	placeOfIcon      = shell32.NewProc("Shell_NotifyIconGetRect")
	createDC         = gdi32.NewProc("CreateCompatibleDC")
	deleteDC         = gdi32.NewProc("DeleteDC")
	createBitmap     = gdi32.NewProc("CreateDIBSection")
	createFont       = gdi32.NewProc("CreateFontW")
	selectObject     = gdi32.NewProc("SelectObject")
	deleteObject     = gdi32.NewProc("DeleteObject")
	setBackground    = gdi32.NewProc("SetBkMode")
	setTextColor     = gdi32.NewProc("SetTextColor")
	flushDrawing     = gdi32.NewProc("GdiFlush")
	ntVersionNumbers = syscall.NewLazyDLL("ntdll.dll").NewProc("RtlGetNtVersionNumbers")
)

// 選單每一行要設定哪些欄位
const (
	maskState  = 0x01
	maskID     = 0x02
	maskSub    = 0x04
	maskText   = 0x40
	maskBitmap = 0x80
	maskKind   = 0x100
)

type rect struct{ left, top, right, bottom int32 }

type menuInfo struct {
	size, mask, style, height uint32
	background                uintptr
	help                      uint32
	data                      uintptr
}

type menuItem struct {
	size, mask, kind, state, id   uint32
	sub, checked, unchecked, data uintptr
	text                          *uint16
	length                        uint32
	bitmap                        uintptr
}

type menu struct {
	handle  uintptr
	actions map[uint32]func()
	bitmaps []uintptr
	size    int32 // 前面的圖示多大
	color   uint32
}

func build(items []Item, window uintptr) *menu {
	const smallWidth = 49
	dpi, _, _ := dpiOfWindow.Call(window)
	size, _, _ := metricsForDPI.Call(smallWidth, dpi)
	m := &menu{actions: map[uint32]func(){}, size: int32(size), color: theme()}
	m.handle = m.fill(items)
	return m
}

func (m *menu) destroy() {
	destroyMenu.Call(m.handle)
	for _, b := range m.bitmaps {
		deleteObject.Call(b)
	}
}

func (m *menu) fill(items []Item) uintptr {
	handle, _, _ := createPopupMenu.Call()
	const styleMask, checkOrBitmap = 0x10, 0x04000000 // 勾勾和圖示共用一欄，前面才不會空一大塊
	info := menuInfo{mask: styleMask, style: checkOrBitmap}
	info.size = uint32(unsafe.Sizeof(info))
	setMenuInfo.Call(handle, uintptr(unsafe.Pointer(&info)))
	for i, x := range items {
		d := menuItem{mask: maskKind | maskState}
		d.size = uint32(unsafe.Sizeof(d))
		switch {
		case x.Text == "":
			d.kind = 0x800 // 分隔線
		case x.More != nil:
			d.mask |= maskSub
			d.sub = m.fill(x.More)
		case x.Do != nil:
			d.mask |= maskID
			d.id = uint32(len(m.actions) + 1)
			m.actions[d.id] = x.Do
		default:
			d.state = 0x03 // 灰色，不能按
		}
		if x.Text != "" {
			d.mask |= maskText
			d.text, _ = syscall.UTF16PtrFromString(caption(x))
		}
		if x.Icon != 0 {
			d.mask |= maskBitmap
			d.bitmap = m.glyph(x.Icon)
		}
		insertMenuItem.Call(handle, uintptr(i), 1, uintptr(unsafe.Pointer(&d)))
	}
	return handle
}

// caption 是清單上的字。tab 後面的會排在右邊，& 要寫兩個才會照樣顯示。
func caption(x Item) string {
	text := x.Text
	if x.Detail != "" {
		text += "\t" + x.Detail
	}
	return strings.ReplaceAll(text, "&", "&&")
}

func trackMenu(menu, window uintptr, x, y int32) uint32 {
	const rightButton, vertical, noNotify, returnID = 0x02, 0x40, 0x80, 0x100
	icon := struct {
		size   uint32
		window uintptr
		id     uint32
		guid   [4]uint32
	}{window: window, id: 1}
	icon.size = uint32(unsafe.Sizeof(icon))
	avoid := struct {
		size uint32
		area rect
	}{}
	avoid.size = uint32(unsafe.Sizeof(avoid))
	placeOfIcon.Call(uintptr(unsafe.Pointer(&icon)), uintptr(unsafe.Pointer(&avoid.area)))
	setForeground.Call(window) // 不先這樣做，點別的地方時清單不會關掉
	id, _, _ := trackPopupMenu.Call(menu, rightButton|vertical|noNotify|returnID, uintptr(x), uintptr(y), window, uintptr(unsafe.Pointer(&avoid)))
	postMessage.Call(window, 0, 0, 0)
	return uint32(id)
}

// theme 讓清單跟著 Windows 的深淺色，回傳圖示要用的顏色。
// 這幾個函式沒有公開的名稱，只能用號碼找。Windows 10 1809 之前沒有，維持淺色。
func theme() uint32 {
	const menuText, white, firstBuild = 7, 0xffffff, 17763
	color, _, _ := systemColor.Call(menuText)
	var major, minor, build uint32
	ntVersionNumbers.Call(uintptr(unsafe.Pointer(&major)), uintptr(unsafe.Pointer(&minor)), uintptr(unsafe.Pointer(&build)))
	if build&0xffff < firstBuild || uxtheme.Load() != nil {
		return uint32(color)
	}
	call := func(number uintptr, args ...uintptr) uintptr {
		at, _, _ := getProcAddress.Call(uxtheme.Handle(), number)
		if at == 0 {
			return 0
		}
		result, _, _ := syscall.SyscallN(at, args...)
		return result
	}
	const refreshPolicy, shouldUseDark, setPreferredMode, flushMenus, allowDark = 104, 132, 135, 136, 1
	call(setPreferredMode, allowDark)
	call(refreshPolicy)
	call(flushMenus)
	if call(shouldUseDark)&0xff != 0 && !highContrast() {
		return white
	}
	return uint32(color)
}

func highContrast() bool {
	const getHighContrast, on = 0x42, 0x1
	d := struct {
		size, flags uint32
		scheme      *uint16
	}{}
	d.size = uint32(unsafe.Sizeof(d))
	ok, _, _ := systemParameters.Call(getHighContrast, uintptr(d.size), uintptr(unsafe.Pointer(&d)), 0)
	return ok != 0 && d.flags&on != 0
}

// glyph 用 Windows 的圖示字型畫出清單前面的圖。
func (m *menu) glyph(r rune) uintptr {
	dc, _, _ := createDC.Call(0)
	defer deleteDC.Call(dc)
	header := struct {
		size                     uint32
		width, height            int32
		planes, bits             uint16
		compression, imageSize   uint32
		xScale, yScale           int32
		colorsUsed, colorsNeeded uint32
	}{size: 40, width: m.size, height: -m.size, planes: 1, bits: 32}
	var pixels unsafe.Pointer
	bitmap, _, _ := createBitmap.Call(dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&pixels)), 0, 0)
	if bitmap == 0 {
		return 0
	}
	m.bitmaps = append(m.bitmaps, bitmap)
	const normal, defaultCharset, antialiased, transparent, white = 400, 1, 4, 1, 0xffffff
	face, _ := syscall.UTF16PtrFromString("Segoe MDL2 Assets")
	font, _, _ := createFont.Call(uintptr(-m.size), 0, 0, 0, normal, 0, 0, 0, defaultCharset, 0, 0, antialiased, 0, uintptr(unsafe.Pointer(face)))
	oldBitmap, _, _ := selectObject.Call(dc, bitmap)
	oldFont, _, _ := selectObject.Call(dc, font)
	setBackground.Call(dc, transparent)
	setTextColor.Call(dc, white)
	text, area := [1]uint16{uint16(r)}, rect{0, 0, m.size, m.size}
	const center, middle, singleLine, noClip = 0x1, 0x4, 0x20, 0x100
	drawText.Call(dc, uintptr(unsafe.Pointer(&text)), 1, uintptr(unsafe.Pointer(&area)), center|middle|singleLine|noClip)
	flushDrawing.Call()
	selectObject.Call(dc, oldFont)
	selectObject.Call(dc, oldBitmap)
	deleteObject.Call(font)
	// 剛才用白色畫，每一點的亮度就是透明度。清單要的是乘過透明度的顏色，順序是藍、綠、紅
	red, green, blue := m.color&0xff, m.color>>8&0xff, m.color>>16&0xff
	dots := unsafe.Slice((*uint32)(pixels), m.size*m.size)
	for i, dot := range dots {
		alpha := dot & 0xff
		dots[i] = alpha<<24 | red*alpha/255<<16 | green*alpha/255<<8 | blue*alpha/255
	}
	runtime.KeepAlive(face)
	return bitmap
}
