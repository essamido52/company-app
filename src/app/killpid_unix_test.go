//go:build !windows

package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// killPID ends a process the test started, on the platforms that have signals.
func killPID(pid int) {
	if pid <= 0 {
		return
	}
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Signal(syscall.SIGKILL)
	}
}

// killByExe ends every process running this exe, restarts included.
func killByExe(exe string) {
	ext := filepath.Ext(exe)
	prev := strings.TrimSuffix(exe, ext) + ".prev" + ext
	_ = exec.Command("pkill", "-f", exe).Run()
	_ = exec.Command("pkill", "-f", prev).Run()
}
