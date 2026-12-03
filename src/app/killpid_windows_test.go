//go:build windows

package app

import (
	"os/exec"
	"path/filepath"
	"strings"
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
	// the updater moves the running exe to <name>.prev.exe and starts a new one, so the
	// old process runs from the .prev image: both names have to be ended
	ext := filepath.Ext(exe)
	prev := strings.TrimSuffix(filepath.Base(exe), ext) + ".prev" + ext
	for _, img := range []string{filepath.Base(exe), prev} {
		_ = exec.Command("taskkill", "/F", "/T", "/IM", img).Run()
	}
}
