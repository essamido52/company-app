package app

import (
	"context"
	"os/exec"
)

// hiddenCommand is the one place a child process is created. Every call goes through
// hideWindow, so on Windows the child gets CREATE_NO_WINDOW and never opens a console
// window in front of the owner: a black window over the program reads as "it hung".
//
// 163: the console window showed up from a helper script's ping. The same rule applies to
// every call, so nothing here builds a command any other way.
func hiddenCommand(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	hideWindow(c)
	return c
}

// hiddenCommandContext is hiddenCommand with a context, for the long-running tool calls.
func hiddenCommandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, name, args...)
	hideWindow(c)
	return c
}
