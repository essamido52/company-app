//go:build windows

package app

import (
	"os/exec"
	"path/filepath"
)

// killPID ends a process the test started. Windows has no signals: taskkill is
// the portable way, and /T takes the children with it.
func killPID(pid int) {
	if pid <= 0 {
		return
	}
	_ = exec.Command("taskkill", "/F", "/T", "/PID", itoa(pid)).Run()
}

// killByExe ends every process running this exe, restarts included: an updater
// starts a new process with a pid the test never saw.
func killByExe(exe string) {
	_ = exec.Command("taskkill", "/F", "/T", "/IM", filepath.Base(exe)).Run()
}
