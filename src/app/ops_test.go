package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Every background operation must report through /api/ops with a valid shared state,
// even before anything has run: Mo never presses anything to learn state.
func TestOpsCoversAllBackgroundWork(t *testing.T) {
	g := testGW(t)
	ops := g.opsSnapshot()
	want := map[string]bool{"probe": false, "bench": false, "update": false, "discovery": false, "mcp": false}
	valid := map[string]bool{"idle": true, "running": true, "done": true, "failed": true, "stopped": true, "paused": true, "blocked": true}
	for _, o := range ops {
		if _, known := want[o.ID]; known {
			want[o.ID] = true
		}
		if !valid[o.State] {
			t.Fatalf("%s: bad state %q", o.ID, o.State)
		}
	}
	for id, seen := range want {
		if !seen {
			t.Fatalf("missing op %s", id)
		}
	}
}

func TestOpsStatesTellTheTruth(t *testing.T) {
	g := testGW(t)

	// probe: running with progress, then done with result and time
	g.probe.mu.Lock()
	g.probe.Running, g.probe.Total, g.probe.Done, g.probe.OK, g.probe.Limited, g.probe.Failed, g.probe.Started = true, 40, 6, 4, 1, 1, "22:01"
	g.probe.mu.Unlock()
	ops := g.opsSnapshot()
	if ops[0].ID != "probe" || ops[0].State != "running" || ops[0].Progress != "6/40" {
		t.Fatalf("%+v", ops[0])
	}
	g.probe.mu.Lock()
	g.probe.Running, g.probe.Finished = false, "22:03"
	g.probe.mu.Unlock()
	ops = g.opsSnapshot()
	if ops[0].State != "done" || ops[0].When != "22:03" || ops[0].Detail == "" {
		t.Fatalf("%+v", ops[0])
	}

	opByID := func(id string) opStatus {
		for _, o := range ops {
			if o.ID == id {
				return o
			}
		}
		t.Fatalf("op %s missing: %+v", id, ops)
		return opStatus{}
	}

	// update: an available newer version shows as installing by itself, an error as failed
	g.mu.Lock()
	g.lastCheckAt = time.Now()
	g.lastUpdate = UpdateInfo{Available: true, Latest: "9.9.9", CheckedAt: "22:04"}
	g.mu.Unlock()
	ops = g.opsSnapshot()
	if o := opByID("update"); o.State != "running" {
		t.Fatalf("%+v", o)
	}
	g.mu.Lock()
	g.lastUpdate = UpdateInfo{Error: updateNetMsg, CheckedAt: "22:05"}
	g.mu.Unlock()
	ops = g.opsSnapshot()
	if o := opByID("update"); o.State != "failed" || !strings.HasPrefix(o.Detail, updateNetMsg) || !strings.Contains(o.Detail, "آخر فحص 22:05") {
		t.Fatalf("%+v", o)
	}

	// when an install attempt ran, its outcome is visible in the detail
	g.mu.Lock()
	g.lastApply, g.lastApplyAt = "فشل التثبيت: تجربة", time.Now()
	g.mu.Unlock()
	ops = g.opsSnapshot()
	if o := opByID("update"); !strings.Contains(o.Detail, "آخر تثبيت") || !strings.Contains(o.Detail, "تجربة") {
		t.Fatalf("%+v", o)
	}

}

func newMuxForOpsTest(g *Gateway) *http.ServeMux {
	mux := http.NewServeMux()
	g.registerOps(mux)
	return mux
}

// The ops endpoint answers 200 with the ops array.
func TestOpsEndpoint(t *testing.T) {
	g := testGW(t)
	mux := newMuxForOpsTest(g)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/ops", nil))
	if rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	var r struct {
		Ops []opStatus `json:"ops"`
	}
	if json.Unmarshal(rec.Body.Bytes(), &r) != nil || len(r.Ops) < 5 {
		t.Fatalf("%s", rec.Body)
	}
}
