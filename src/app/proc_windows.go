//go:build windows

package app

import (
	"os/exec"
	"syscall"
)

// hideWindow stops a child console program from opening its own window (flashing windows every few seconds).
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}

// detach starts the restarted program outside our process group. 163: no console window
// of its own (CREATE_NO_WINDOW, not CREATE_NEW_CONSOLE): the app is a GUI exe, so a new
// console was a black window the owner saw on every restart.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000 | 0x00000200} // CREATE_NO_WINDOW | CREATE_NEW_PROCESS_GROUP
}
