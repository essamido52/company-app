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

// detach starts the restarted program in its own console window (like a normal launch), outside our process group.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000010 | 0x00000200} // CREATE_NEW_CONSOLE | CREATE_NEW_PROCESS_GROUP
}
