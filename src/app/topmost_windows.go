//go:build windows

package app

// A18 group 2 #16: keep the app window above the others, by direct user32
// calls. The window is found by its title ("Zaynox"), among visible top-level
// windows only. Code-only until a Windows run confirms it.

import (
	"errors"
	"syscall"
	"unsafe"
)

const windowTopmostSupported = true

var (
	pEnumWindows   = user32.NewProc("EnumWindows")
	pGetWindowText = user32.NewProc("GetWindowTextW")
	pIsWindowVis   = user32.NewProc("IsWindowVisible")
	pSetWindowPos  = user32.NewProc("SetWindowPos")
	pGetWindowPID  = user32.NewProc("GetWindowThreadProcessId")
	hwndTopmost    = ^uintptr(0) // (HWND)-1
	hwndNoTopmost  = ^uintptr(1) // (HWND)-2
)

const (
	swpNoSize     = 0x0001
	swpNoMove     = 0x0002
	swpNoActivate = 0x0010
)

// setWindowTopmost returns how many windows were changed. Zero means the app
// window was not found (it is not open as its own window).
func setWindowTopmost(on bool) (int, error) {
	n := 0
	after := hwndNoTopmost
	if on {
		after = hwndTopmost
	}
	cb := syscall.NewCallback(func(hwnd, lp uintptr) uintptr {
		if v, _, _ := pIsWindowVis.Call(hwnd); v == 0 {
			return 1
		}
		buf := make([]uint16, 64)
		l, _, _ := pGetWindowText.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), 64)
		if l == 0 {
			return 1
		}
		if syscall.UTF16ToString(buf[:l]) == "Zaynox" {
			if r, _, _ := pSetWindowPos.Call(hwnd, after, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate); r != 0 {
				n++
			}
		}
		return 1
	})
	if r, _, _ := pEnumWindows.Call(cb, 0); r == 0 {
		return 0, errors.New("ويندوز مرضيش يعدّد النوافذ")
	}
	return n, nil
}
