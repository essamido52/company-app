package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A hand-off written into state.json by another process must survive this process's own
// saves. On the Windows swap test it did not: the field was gone after the app ran, so the
// next start had nothing to act on and tried nothing at all.
func TestSaveStateKeepsAHandoffWrittenByAnotherProcess(t *testing.T) {
	root := t.TempDir()
	g, err := newTestGateway(t, root)
	if err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(root, "data", "state.json")
	os.MkdirAll(filepath.Dir(state), 0o755)
	handoff := `{"cool":{},"strikes":{},"acc":{},"applied_version":"native-win-78-test",` +
		`"applied_at":"2026-12-07T22:00:00Z","some_future_key":"keep me"}`
	if err := os.WriteFile(state, []byte(handoff), 0o644); err != nil {
		t.Fatal(err)
	}
	// a save from a process that never read the file (a periodic check, an exit) must not
	// wipe what is there
	g.saveState()
	var got map[string]any
	b, err := os.ReadFile(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("state file is not valid json after the save: %v (%s)", err, b)
	}
	if got["applied_version"] != "native-win-78-test" {
		t.Fatalf("the hand-off was wiped by a save: %v", got)
	}
	if got["some_future_key"] != "keep me" {
		t.Fatalf("a key this build does not know was dropped: %v", got)
	}
}

// Once this process has acted on the hand-off, the keys go away instead of coming back
// on every later start.
func TestSaveStateDropsAConsumedHandoff(t *testing.T) {
	root := t.TempDir()
	g, err := newTestGateway(t, root)
	if err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(root, "data", "state.json")
	os.MkdirAll(filepath.Dir(state), 0o755)
	os.WriteFile(state, []byte(`{"cool":{},"strikes":{},"acc":{},"applied_version":"native-win-78-test"}`), 0o644)
	g.loadState() // consumes the hand-off, then records what it found
	g.saveState()
	b, _ := os.ReadFile(state)
	if strings.Contains(string(b), "applied_version") {
		t.Fatalf("a consumed hand-off must not be kept on disk: %s", b)
	}
}

// Every start must say which state file it read and why it did or did not retry the swap:
// without that line, "no attempt happened" cannot be told apart from "nothing was staged".
func TestStartLogNamesTheStateFileAndTheRetryReason(t *testing.T) {
	root := t.TempDir()
	g, err := newTestGateway(t, root)
	if err != nil {
		t.Fatal(err)
	}
	g.loadState()
	log, err := os.ReadFile(filepath.Join(root, "data", "logs", "update.log"))
	if err != nil {
		t.Fatalf("no update log written: %v", err)
	}
	text := string(log)
	// the line names the exact file whether the read worked or failed: "read the wrong
	// file" and "nothing staged" must not look the same from outside
	if !strings.Contains(text, filepath.Join(root, "data", "state.json")) {
		t.Fatalf("the log must name the state file it read: %s", text)
	}
	if !strings.Contains(text, "state read") {
		t.Fatalf("the log must record the state read: %s", text)
	}
	if !strings.Contains(text, "retry skipped:") {
		t.Fatalf("the log must say why the swap was not retried: %s", text)
	}
}
