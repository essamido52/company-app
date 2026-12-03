package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The permission check only matters if the real write path asks it. This proves
// a read-only role blocks a model file write, and that no config means no change.
func TestWriteGateBlocksReadOnlyRole(t *testing.T) {
	g := testGW(t)
	if ok, why := g.writeGate("المراجع", "main.go", 1); !ok {
		t.Fatalf("no roles.json must allow, got denied: %s", why)
	}
	rf := RoleFile{Roles: map[string]RoleRule{
		"reviewer": {ReadOnly: true},
		"builder":  {AllowedGlobs: []string{"src/**"}},
	}}
	b, _ := json.Marshal(rf)
	os.MkdirAll(g.P.Data(), 0o755)
	if err := os.WriteFile(filepath.Join(g.P.Data(), "roles.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, why := g.writeGate("المراجع", "main.go", 1); ok || why == "" {
		t.Fatalf("reviewer must be blocked from writing, got allow=%v why=%q", ok, why)
	}
	if ok, why := g.writeGate("فريق البناء", "src/main.go", 1); !ok {
		t.Fatalf("builder inside its glob must be allowed, got %s", why)
	}
	if ok, _ := g.writeGate("فريق البناء", "docs/readme.md", 1); ok {
		t.Fatalf("builder outside its glob must be denied")
	}
}

// Auto-approve: no config keeps the old behaviour, and a config that leaves
// write_file manual blocks the write with a reason.
func TestAutoApproveGatesWritesWhenConfigured(t *testing.T) {
	g := testGW(t)
	if ok, _, configured := g.autoOK("write_file", "a.go", 1); !ok || configured {
		t.Fatalf("no config must stay neutral-allow, got ok=%v configured=%v", ok, configured)
	}
	cfg := AutoApproveCfg{Enabled: map[string]bool{"write_file": false, "delete": false, "run_command": false, "commit": false, "network": false}}
	b, _ := json.Marshal(cfg)
	os.MkdirAll(g.P.Data(), 0o755)
	os.WriteFile(filepath.Join(g.P.Data(), "autoapprove.json"), b, 0o644)
	ok, why, configured := g.autoOK("write_file", "a.go", 1)
	if !configured || ok || why == "" {
		t.Fatalf("configured manual write must be blocked with a reason, got ok=%v why=%q configured=%v", ok, why, configured)
	}
}
