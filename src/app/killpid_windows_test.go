//go:build windows

package app

import "os/exec"

// killPID ends a process the test started. Windows has no signals: taskkill is
// the portable way, and /T takes the children with it.
func killPID(pid int) {
	if pid <= 0 {
		return
	}
	_ = exec.Command("taskkill", "/F", "/T", "/PID", itoa(pid)).Run()
}
