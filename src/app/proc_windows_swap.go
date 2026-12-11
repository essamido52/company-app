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
	// 163: the first try gives the helper a hidden console (CREATE_NO_WINDOW) instead of
	// no console at all. A helper with no console makes every console tool inside the
	// script open its own window: the owner saw a black window titled
	// "ping -n 2 127.0.0.1" sitting over the program. With a console that is only hidden,
	// ping, powershell and taskkill inherit it and nothing appears on screen.
	if err := swapStart(script, swapFlagNoWindow|swapFlagNewProcessGroup); err == nil {
		return nil
	} else if swapSpawnLog != nil {
		swapSpawnLog("swap helper hidden-console start failed: " + err.Error())
	}
	return swapSpawnChain(func(flags uint32) error { return swapStart(script, flags) }, swapSpawnLog)
}

// swapStart starts the helper once with the given creation flags.
func swapStart(script string, flags uint32) error {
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
}
