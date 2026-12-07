//go:build windows

package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// swapSpawn starts the swap helper so that nothing can take it down mid-swap: its own
// process group, no console window, and — when the surrounding job object allows it —
// outside that job, so a job kill or a taskkill of the app's tree cannot reach it.
// A job that forbids breakaway refuses the call, so it is tried once with and once
// without.
func swapSpawn(script string) error {
	const (
		detachedProcess  = 0x00000008
		newProcessGroup  = 0x00000200
		breakawayFromJob = 0x01000000
	)
	var last error
	for _, flags := range []uint32{
		detachedProcess | newProcessGroup | breakawayFromJob,
		detachedProcess | newProcessGroup,
	} {
		c := exec.Command("cmd")
		c.SysProcAttr = &syscall.SysProcAttr{
			CmdLine:       swapCmdLine(script),
			HideWindow:    true,
			CreationFlags: flags,
		}
		c.Dir = filepath.Dir(script)
		// the helper writes its own log; its console output goes to a file as well, never
		// to a pipe: a pipe dies with this process and takes the helper's stderr with it
		out, oerr := os.OpenFile(script+".out.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if oerr == nil {
			c.Stdout, c.Stderr = out, out
		}
		err := c.Start()
		if out != nil {
			out.Close() // the child holds its own handle now
		}
		if err == nil {
			return nil
		}
		last = err
	}
	return last
}
