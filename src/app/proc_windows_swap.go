//go:build windows

package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// swapCmdExe is cmd.exe by full path. The app is started by a shortcut, so its PATH is not
// the one a terminal has: a PATH without System32, or one carrying something else named
// cmd, must not decide whether an update can install.
func swapCmdExe() string {
	if v := strings.TrimSpace(os.Getenv("COMSPEC")); v != "" {
		return v
	}
	return `C:\Windows\System32\cmd.exe`
}

// swapSpawn starts the swap helper through swapSpawnChain, so a refused flag set is not
// the end of the update. The helper writes its own log; its console output goes to a file
// as well, never to a pipe: a pipe dies with this process and takes the helper's stderr
// with it.
func swapSpawn(script string) error {
	return swapSpawnChain(func(flags uint32) error {
		c := exec.Command(swapCmdExe())
		c.SysProcAttr = &syscall.SysProcAttr{
			CmdLine:       swapCmdLine(script),
			HideWindow:    true,
			CreationFlags: flags,
		}
		c.Dir = filepath.Dir(script)
		out, oerr := os.OpenFile(script+".out.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if oerr == nil {
			c.Stdout, c.Stderr = out, out
		}
		err := c.Start()
		if out != nil {
			out.Close() // the child holds its own handle now
		}
		return err
	}, swapSpawnLog)
}
