package app

import (
	"strings"
	"testing"
	"time"
)

func opByID(ops []opStatus, id string) opStatus {
	for _, o := range ops {
		if o.ID == id {
			return o
		}
	}
	return opStatus{}
}

// The ops card and the add-ons card must count the same servers (local + scout remote).
func TestOpsMCPCountMatchesToolsList(t *testing.T) {
	g := testGW(t)
	g.mcp.mu.Lock()
	g.mcp.At = time.Now()
	g.mcp.mu.Unlock()
	g.scout.mu.Lock()
	g.scout.Remote = []mcpServer{{Name: "DeepWiki"}, {Name: "Cloudflare Docs"}}
	g.scout.mu.Unlock()
	d := opByID(g.opsSnapshot(), "mcp").Detail
	if !strings.Contains(d, "لقى 2 إضافة") {
		t.Fatalf("ops says %q but the add-ons card lists 2", d)
	}
}

// After the restart, the update line must say running, not "will restart".
func TestOpsUpdateLineFlipsToRunning(t *testing.T) {
	g := testGW(t)
	g.mu.Lock()
	g.lastApply, g.lastApplyAt = "اتثبت "+Version+" وبيتعمل restart", time.Now()
	g.mu.Unlock()
	d := opByID(g.opsSnapshot(), "update").Detail
	if !strings.Contains(d, "شغال "+Version) || strings.Contains(d, "بيتعمل restart") {
		t.Fatalf("stale update text: %q", d)
	}
}

// Identical checks must not flood update.log: one line, then silence, until something changes.
func TestUpdateCheckLogOnlyOnChange(t *testing.T) {
	g := testGW(t)
	silent := func() UpdateInfo { return UpdateInfo{} }
	_ = silent
	for i := 0; i < 5; i++ {
		g.logCheckLine("check: same")
	}
	g.logCheckLine("check: different")
	n := strings.Count(strings.Join(tailLines(g.P.Logs()+"/update.log", 50), "\n"), "check:")
	if n != 2 {
		t.Fatalf("expected 2 check lines, got %d", n)
	}
}
