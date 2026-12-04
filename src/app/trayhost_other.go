//go:build !windows

package app

import "errors"

// The tray icon and the global hotkey are Windows only (direct user32/shell32
// calls, no GUI framework). Here the honest answer is "not available".
const traySupported = false

func trayStart(onOpen, onQuick func()) error {
	return errors.New("أيقونة التراى والاختصار العام مش متاحين على النظام ده (ويندوز بس)")
}

func trayStop() {}
