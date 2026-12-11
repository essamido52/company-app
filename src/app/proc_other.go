//go:build !windows

package app

import (
	"os/exec"
	"path/filepath"
	"syscall"
)

func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func hideWindow(cmd *exec.Cmd) {}

// swapSpawn on a system without cmd.exe: the helper is a .bat, so this reports the honest
// error instead of pretending an install happened.
func swapSpawn(script string) error {
	c := hiddenCommand("cmd", "/c", script)
	c.Dir = filepath.Dir(script)
	return c.Start()
}
