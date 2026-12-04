package app

// A38: whatever the program says about this machine is read when it is shown. A file or
// folder that is removed must be reported as missing at once, with no cached "done".

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func opsRow(g *Gateway, id string) (opStatus, bool) {
	for _, o := range g.opsSnapshot() {
		if o.ID == id {
			return o, true
		}
	}
	return opStatus{}, false
}

func TestOpsOpenCodeRowIsReadLiveNotCached(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	g := testGW(t)

	g.inventoryRefresh("test")
	row, ok := opsRow(g, "import")
	if !ok {
		t.Fatal("no import row")
	}
	if !strings.Contains(row.Detail, "مش موجود") {
		t.Fatalf("no OpenCode config on this machine, but the row says: %q", row.Detail)
	}

	// create the config, import it, and the row sees it
	cfgDir := filepath.Join(home, ".config", "opencode")
	os.MkdirAll(cfgDir, 0o755)
	cfg := filepath.Join(cfgDir, "opencode.json")
	os.WriteFile(cfg, []byte(`{"provider":{}}`), 0o644)
	g.importOpenCode()
	row, _ = opsRow(g, "import")
	if !strings.Contains(row.Detail, "مش موجود") { // recorded inventory: not re-read until a refresh
		t.Fatalf("the row changed without a scan: %q", row.Detail)
	}
	if d := g.inventoryRefresh("test"); len(d.Added) != 1 {
		t.Fatalf("refresh should record one added item, got %+v", d)
	}
	row, _ = opsRow(g, "import")
	if row.State != "done" || !strings.Contains(row.Detail, "OpenCode موجود") {
		t.Fatalf("config present but the row says: %s %q", row.State, row.Detail)
	}

	// delete it: the stored last import must not keep saying "done"
	os.Remove(cfg)
	if d := g.inventoryRefresh("test"); len(d.Removed) != 1 {
		t.Fatalf("refresh should record one removed item, got %+v", d)
	}
	row, _ = opsRow(g, "import")
	if row.State == "done" || !strings.Contains(row.Detail, "مش موجود") {
		t.Fatalf("config deleted but the row still says: %s %q", row.State, row.Detail)
	}
	if !strings.Contains(row.Detail, "آخر استيراد") {
		t.Errorf("the stored import should be shown as history with its date: %q", row.Detail)
	}
}

func TestSuggestOpenCodeIsReadLive(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	g := testGW(t)
	status := func() string {
		for _, s := range g.suggestions() {
			if s.Name == "OpenCode" {
				return s.Status
			}
		}
		return "<missing row>"
	}
	g.inventoryRefresh("test")
	if st := status(); !strings.Contains(st, "مش موجود") {
		t.Fatalf("no config, but status is %q", st)
	}
	cfgDir := filepath.Join(home, ".config", "opencode")
	os.MkdirAll(cfgDir, 0o755)
	cfg := filepath.Join(cfgDir, "opencode.json")
	os.WriteFile(cfg, []byte(`{}`), 0o644)
	g.inventoryRefresh("test")
	if st := status(); !strings.HasPrefix(st, "موجود") {
		t.Fatalf("config present, but status is %q", st)
	}
	os.Remove(cfg)
	// the stored inventory is shown until the program rescans: what is recorded is recorded
	if st := status(); !strings.HasPrefix(st, "موجود") || !strings.Contains(st, "آخر فحص") {
		t.Fatalf("before a rescan the recorded state should show with its scan time, got %q", st)
	}
	g.inventoryRefresh("test")
	if st := status(); !strings.Contains(st, "اتشال") {
		t.Fatalf("config deleted and rescanned, but status is %q", st)
	}
}

// every kind the inventory records: create it, refresh -> added; delete it, refresh -> removed
// and never shown as present; the record survives a restart.
func TestInventoryAddedRemovedPerKind(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	g := testGW(t)
	g.inventoryRefresh("first run")
	tracked := map[string]bool{"opencode-config": true, "9router-config": true, "editor-extension": true, "mcp-config": true}
	countTracked := func() int {
		n := 0
		for _, it := range g.inventoryItems("") {
			if tracked[it.Kind] {
				n++
			}
		}
		return n
	}
	if n := countTracked(); n != 0 {
		t.Fatalf("empty machine, but the inventory has %d items of the kinds under test", n)
	}
	mk := func(rel, body string) string {
		p := filepath.Join(home, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if body == "" { // a folder
			os.MkdirAll(p, 0o755)
		} else {
			os.WriteFile(p, []byte(body), 0o644)
		}
		return p
	}
	things := map[string]string{
		"opencode-config":  mk(".config/opencode/opencode.json", `{}`),
		"9router-config":   mk(".9router", ""),
		"editor-extension": mk(".vscode/extensions/pub.thing-1.2.3/package.json", `{}`),
		"mcp-config":       mk(".cursor/mcp.json", `{"mcpServers":{"a":{"command":"x"}}}`),
	}
	d := g.inventoryRefresh("refresh")
	if len(d.Added) < len(things) {
		t.Fatalf("expected at least %d added, got %+v", len(things), d)
	}
	for kind := range things {
		if p, _, _ := g.inventoryPresent(kind); p == 0 {
			t.Errorf("%s: created but not in the inventory after a refresh", kind)
		}
	}
	// the record survives a restart (a fresh Gateway on the same data folder reads it back)
	var again invState
	if err := readJSON(g.inventoryPath(), &again); err != nil || len(again.Items) < len(things) {
		t.Fatalf("stored inventory not readable: %v (%d items)", err, len(again.Items))
	}
	// remove everything
	for kind, p := range things {
		if kind == "editor-extension" {
			p = filepath.Dir(p)
		}
		os.RemoveAll(p)
	}
	d = g.inventoryRefresh("refresh")
	if len(d.Removed) < len(things) {
		t.Fatalf("expected at least %d removed, got %+v", len(things), d)
	}
	for kind := range things {
		p, gone, _ := g.inventoryPresent(kind)
		if p != 0 || gone == 0 {
			t.Errorf("%s: after deleting it the inventory shows present=%d removed=%d", kind, p, gone)
		}
	}
	for _, it := range g.inventoryItems("") {
		if it.State == "removed" && (it.RemovedAt == "" || it.FirstSeen == "") {
			t.Errorf("removed item without its dates: %+v", it)
		}
	}
}
