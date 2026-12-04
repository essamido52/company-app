//go:build !windows

package main

import (
	"io"
	"os/exec"
)

// runBat on a system without cmd.exe: report the honest error.
func runBat(path string, out io.Writer) error {
	c := exec.Command("cmd", "/c", path)
	c.Stdout, c.Stderr = out, out
	return c.Run()
}
