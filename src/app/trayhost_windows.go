//go:build windows

package app

// A18 group 5 #8: a real tray icon and a global hotkey on Windows, by calling
// user32/shell32 directly (no GUI framework, the exe stays light). Opt-in only:
// nothing is created until the owner turns background mode on. Code-only until a
// Windows run confirms it: this file is built and vetted for windows from Linux.

import (
	"errors"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

const traySupported = true

var (
	user32          = syscall.NewLazyDLL("user32.dll")
	shell32         = syscall.NewLazyDLL("shell32.dll")
	kernel32        = syscall.NewLazyDLL("kernel32.dll")
	pRegisterClass  = user32.NewProc("RegisterClassExW")
	pCreateWindow   = user32.NewProc("CreateWindowExW")
	pDefWindowProc  = user32.NewProc("DefWindowProcW")
	pGetMessage     = user32.NewProc("GetMessageW")
	pDispatch       = user32.NewProc("DispatchMessageW")
	pPostMessage    = user32.NewProc("PostMessageW")
	pDestroyWindow  = user32.NewProc("DestroyWindow")
	pPostQuit       = user32.NewProc("PostQuitMessage")
	pRegisterHotKey = user32.NewProc("RegisterHotKey")
	pUnregHotKey    = user32.NewProc("UnregisterHotKey")
	pLoadIcon       = user32.NewProc("LoadIconW")
	pCreateMenu     = user32.NewProc("CreatePopupMenu")
	pAppendMenu     = user32.NewProc("AppendMenuW")
	pTrackMenu      = user32.NewProc("TrackPopupMenu")
	pDestroyMenu    = user32.NewProc("DestroyMenu")
	pGetCursorPos   = user32.NewProc("GetCursorPos")
	pSetForeground  = user32.NewProc("SetForegroundWindow")
	pNotifyIcon     = shell32.NewProc("Shell_NotifyIconW")
	pModuleHandle   = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmUser        = 0x0400
	wmTrayEvent   = wmUser + 1
	wmStopTray    = wmUser + 2
	wmHotkey      = 0x0312
	wmLButtonUp   = 0x0202
	wmRButtonUp   = 0x0205
	wmCommand     = 0x0111
	nimAdd        = 0
	nimDelete     = 2
	nifMessage    = 1
	nifIcon       = 2
	nifTip        = 4
	modAlt        = 1
	modControl    = 2
	modNoRepeat   = 0x4000
	idiApp        = 32512
	mfString      = 0
	tpmRightAlign = 0x0008
	tpmBottom     = 0x0020
	menuOpen      = 1
	menuHide      = 2
	hwndMessage   = ^uintptr(2) // (HWND)-3
)

type trayPoint struct{ X, Y int32 }

type trayMsg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      trayPoint
}

type trayWndClass struct {
	CbSize     uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type notifyIconData struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         [16]byte
	HBalloonIcon     uintptr
}

var trayHost struct {
	mu      sync.Mutex
	hwnd    uintptr
	running bool
	open    func()
	quick   func()
}

// trayStart shows the tray icon and registers Ctrl+Alt+Z. onOpen runs on a
// click on the icon, the "open" menu item, or the hotkey. Safe to call twice.
func trayStart(onOpen, onQuick func()) error {
	trayHost.mu.Lock()
	if trayHost.running {
		trayHost.mu.Unlock()
		return nil
	}
	trayHost.running = true
	trayHost.open = onOpen
	trayHost.quick = onQuick
	trayHost.mu.Unlock()
	ready := make(chan error, 1)
	go trayLoop(ready)
	return <-ready
}

// trayStop removes the icon and the hotkey.
func trayStop() {
	trayHost.mu.Lock()
	h := trayHost.hwnd
	trayHost.mu.Unlock()
	if h != 0 {
		pPostMessage.Call(h, wmStopTray, 0, 0)
	}
}

func trayFail(ready chan error, msg string) {
	trayHost.mu.Lock()
	trayHost.running = false
	trayHost.hwnd = 0
	trayHost.mu.Unlock()
	ready <- errors.New(msg)
}

func trayLoop(ready chan error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	inst, _, _ := pModuleHandle.Call(0)
	name, _ := syscall.UTF16PtrFromString("ZaynoxTrayWnd")
	var nid notifyIconData
	wndProc := syscall.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
		switch uint32(msg) {
		case wmTrayEvent:
			switch uint32(lp) {
			case wmLButtonUp:
				trayFireOpen()
			case wmRButtonUp:
				trayMenu(hwnd)
			}
			return 0
		case wmHotkey:
			if wp == 2 {
				trayFireQuick()
			} else {
				trayFireOpen()
			}
			return 0
		case wmCommand:
			switch wp & 0xFFFF {
			case menuOpen:
				trayFireOpen()
			case menuHide:
				pPostMessage.Call(hwnd, wmStopTray, 0, 0)
			}
			return 0
		case wmStopTray:
			pNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
			pUnregHotKey.Call(hwnd, 1)
			pUnregHotKey.Call(hwnd, 2)
			pDestroyWindow.Call(hwnd)
			return 0
		case 0x0002: // WM_DESTROY
			pPostQuit.Call(0)
			return 0
		}
		r, _, _ := pDefWindowProc.Call(hwnd, msg, wp, lp)
		return r
	})
	wc := trayWndClass{WndProc: wndProc, Instance: inst, ClassName: name}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	// a repeated class registration returns 0 with "class exists": fine to go on
	pRegisterClass.Call(uintptr(unsafe.Pointer(&wc)))
	hwnd, _, _ := pCreateWindow.Call(0, uintptr(unsafe.Pointer(name)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, inst, 0)
	if hwnd == 0 {
		trayFail(ready, "مقدرتش أعمل نافذة التراى")
		return
	}
	icon, _, _ := pLoadIcon.Call(0, idiApp)
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = hwnd
	nid.UID = 1
	nid.UFlags = nifMessage | nifIcon | nifTip
	nid.UCallbackMessage = wmTrayEvent
	nid.HIcon = icon
	tip, _ := syscall.UTF16FromString("Zaynox")
	copy(nid.SzTip[:], tip)
	if r, _, _ := pNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&nid))); r == 0 {
		pDestroyWindow.Call(hwnd)
		trayFail(ready, "ويندوز رفض أيقونة التراى")
		return
	}
	// Ctrl+Alt+Z. If another program owns it the icon still works: say so.
	hk, _, _ := pRegisterHotKey.Call(hwnd, 1, modControl|modAlt|modNoRepeat, 'Z')
	// Ctrl+Alt+Q opens the quick-question box. A clash on this one is not fatal.
	pRegisterHotKey.Call(hwnd, 2, modControl|modAlt|modNoRepeat, 'Q')
	trayHost.mu.Lock()
	trayHost.hwnd = hwnd
	trayHost.mu.Unlock()
	if hk == 0 {
		ready <- errors.New("")
	} else {
		ready <- nil
	}
	var m trayMsg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pDispatch.Call(uintptr(unsafe.Pointer(&m)))
	}
	trayHost.mu.Lock()
	trayHost.running = false
	trayHost.hwnd = 0
	trayHost.mu.Unlock()
}

func trayFireQuick() {
	trayHost.mu.Lock()
	f := trayHost.quick
	trayHost.mu.Unlock()
	if f != nil {
		go f()
	}
}

func trayFireOpen() {
	trayHost.mu.Lock()
	f := trayHost.open
	trayHost.mu.Unlock()
	if f != nil {
		go f()
	}
}

func trayMenu(hwnd uintptr) {
	menu, _, _ := pCreateMenu.Call()
	if menu == 0 {
		return
	}
	defer pDestroyMenu.Call(menu)
	o, _ := syscall.UTF16PtrFromString("افتح الواجهة")
	h, _ := syscall.UTF16PtrFromString("شيل الأيقونة (البرنامج يفضل شغال)")
	pAppendMenu.Call(menu, mfString, menuOpen, uintptr(unsafe.Pointer(o)))
	pAppendMenu.Call(menu, mfString, menuHide, uintptr(unsafe.Pointer(h)))
	var pt trayPoint
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pSetForeground.Call(hwnd) // the menu closes on a click elsewhere only after this
	pTrackMenu.Call(menu, tpmRightAlign|tpmBottom, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
}
