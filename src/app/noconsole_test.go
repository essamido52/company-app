package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 163: no child process may open a console window in front of the owner. The owner saw a
// black window titled "ping -n 2 127.0.0.1" sitting over the program: the swap helper had
// no console of its own, so every console tool inside its script got one of its own.
//
// The rule is checked on the tree, because it is a Windows behaviour that a Linux run
// cannot show: a command is only built through hiddenCommand/hiddenCommandContext, and
// those are the only two places exec.Command is called.
func TestEveryChildProcessIsStartedWithoutAConsoleWindow(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("listing the package: %v", err)
	}
	allowed := map[string]bool{"proc_exec.go": true, "proc_windows_swap.go": true}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || allowed[name] {
			continue
		}
		src, rerr := os.ReadFile(name)
		if rerr != nil {
			t.Fatalf("reading %s: %v", name, rerr)
		}
		body := string(src)
		for _, needle := range []string{"exec.Command(", "exec.CommandContext("} {
			if strings.Contains(body, needle) {
				t.Fatalf("%s builds a child with %s: every start goes through hiddenCommand so Windows never shows a console window", name, needle)
			}
		}
	}
}

// The wrapper itself must carry the Windows flag, or the rule above hides nothing.
func TestHiddenCommandSetsTheNoWindowFlag(t *testing.T) {
	src := readSource(t, "proc_exec.go")
	for _, want := range []string{"hiddenCommand(", "hiddenCommandContext(", "hideWindow(c)"} {
		if !strings.Contains(src, want) {
			t.Fatalf("proc_exec.go must be the one place a child is built: %q is missing", want)
		}
	}
	win := readSource(t, "proc_windows.go")
	if !lineWith(win, "HideWindow:", "true") {
		t.Fatalf("hideWindow must set HideWindow")
	}
	if !strings.Contains(win, "0x08000000") {
		t.Fatalf("hideWindow must set CREATE_NO_WINDOW (0x08000000)")
	}
	if !strings.Contains(win, "// CREATE_NO_WINDOW") {
		t.Fatalf("the flag must say what it is")
	}
}

// The restart path is a start too: CREATE_NEW_CONSOLE there was a black window on every
// relaunch, and the app is a GUI exe that needs no console at all.
func TestRelaunchDoesNotCreateAConsoleWindow(t *testing.T) {
	win := readSource(t, "proc_windows.go")
	i := strings.Index(win, "func detach(")
	if i < 0 {
		t.Fatalf("detach is missing")
	}
	body := win[i:]
	if j := strings.Index(body, "\n}"); j > 0 {
		body = body[:j]
	}
	if strings.Contains(body, "0x00000010") {
		t.Fatalf("detach still asks for CREATE_NEW_CONSOLE: %s", body)
	}
	if !strings.Contains(body, "0x08000000") {
		t.Fatalf("detach must use CREATE_NO_WINDOW: %s", body)
	}
}

// The swap helper is the process the owner actually saw. It is started with a console that
// exists but is hidden, so the tools its script runs inherit it instead of opening windows.
func TestSwapHelperStartsWithAHiddenConsoleFirst(t *testing.T) {
	chain := readSource(t, "swap_spawn.go")
	if !strings.Contains(chain, "swapFlagNoWindow = 0x08000000") {
		t.Fatalf("the hidden-console flag must be defined next to the other swap flags")
	}
	spawn := readSource(t, "proc_windows_swap.go")
	if !strings.Contains(spawn, "swapFlagNoWindow") {
		t.Fatalf("the helper must be started with a hidden console, not with no console at all")
	}
	i := strings.Index(spawn, "func swapSpawn(")
	if i < 0 {
		t.Fatalf("swapSpawn is missing")
	}
	head := spawn[i:]
	if j := strings.Index(head, "swapSpawnChain("); j > 0 {
		head = head[:j]
	}
	if !strings.Contains(head, "swapStart(script, swapFlagNoWindow") {
		t.Fatalf("the hidden-console start must be tried before the detached chain:\n%s", head)
	}
}
