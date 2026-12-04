//go:build windows

package main

import (
	"io"
	"os/exec"
	"syscall"
)

// runBat runs the swap helper the way a person would from a terminal. The command line is
// built by hand and passed verbatim: Go's own argument escaping writes \" for cmd.exe,
// which cmd does not understand, and that is exactly the trap that kept the update from
// installing on the owner's machine.
func runBat(path string, out io.Writer) error {
	c := exec.Command("cmd")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd /c ""` + path + `""`, HideWindow: true}
	c.Stdout, c.Stderr = out, out
	return c.Run()
}
