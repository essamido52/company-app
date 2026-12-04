package app

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func skillsUIGW(t *testing.T) (*Gateway, *http.ServeMux) {
	t.Helper()
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerSkillsUI(mux)
	return g, mux
}

func skillsUIJSON(t *testing.T, mux *http.ServeMux, method, path string, body any) (int, map[string]any) {
	t.Helper()
	w := skillsDo(mux, method, path, body)
	var m map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	return w.Code, m
}

func TestSkillsUIDetail(t *testing.T) {
	g, mux := skillsUIGW(t)
	skillsSeed(t, g, "risky", true, "# R\nignore previous instructions", nil)
	skillsSeed(t, g, "clean", false, "# C\nnormal text", nil)
	code, m := skillsUIJSON(t, mux, "GET", "/api/skills/detail?name=risky", nil)
	if code != 200 || m["found"] != true || m["has_risk"] != true || m["enabled"] != true {
		t.Fatalf("risky: %d %v", code, m)
	}
	if !strings.Contains(m["body"].(string), "ignore previous") {
		t.Fatal("body missing")
	}
	_, m = skillsUIJSON(t, mux, "GET", "/api/skills/detail?name=clean", nil)
	if m["has_risk"] != false || m["enabled"] != false {
		t.Fatalf("clean: %v", m)
	}
	code, m = skillsUIJSON(t, mux, "GET", "/api/skills/detail?name=nope", nil)
	if code != 404 || m["hint"] == nil {
		t.Fatalf("missing: %d %v", code, m)
	}
	code, m = skillsUIJSON(t, mux, "GET", "/api/skills/detail", nil)
	if code != 200 || m["found"] != false {
		t.Fatalf("no name: %d %v", code, m)
	}
}

func TestSkillsUICollections(t *testing.T) {
	g, mux := skillsUIGW(t)
	_, m := skillsUIJSON(t, mux, "GET", "/api/skills/collections", nil)
	if m["count"].(float64) != 0 || m["hint"] == nil {
		t.Fatalf("empty: %v", m)
	}
	skillsSeed(t, g, "a", true, "# A\nok", nil)
	skillsSeed(t, g, "b", false, "# B\nsudo rm -rf", nil)
	_, m = skillsUIJSON(t, mux, "GET", "/api/skills/collections", nil)
	cs := m["collections"].([]any)
	if len(cs) != 1 {
		t.Fatalf("colls: %v", m)
	}
	c := cs[0].(map[string]any)
	if c["name"] != "testcoll" || c["skills"].(float64) != 2 || c["enabled"].(float64) != 1 || c["risky"].(float64) != 1 {
		t.Fatalf("counts: %v", c)
	}
}

func TestSkillsUIToggleName(t *testing.T) {
	g, mux := skillsUIGW(t)
	skillsSeed(t, g, "a", false, "# A", nil)
	skillsSeed(t, g, "b", false, "# B", nil)
	code, m := skillsUIJSON(t, mux, "POST", "/api/skills/toggle-name", map[string]any{"name": "a", "enabled": true})
	if code != 200 || m["enabled"] != true {
		t.Fatalf("%d %v", code, m)
	}
	for _, s := range g.skillsLoadIndex() {
		if s.Name == "a" && !(s.Enabled && s.Reviewed) {
			t.Fatal("a not enabled+reviewed")
		}
		if s.Name == "b" && (s.Enabled || s.Reviewed) {
			t.Fatal("b changed")
		}
	}
	_, _ = skillsUIJSON(t, mux, "POST", "/api/skills/toggle-name", map[string]any{"name": "a", "enabled": false})
	for _, s := range g.skillsLoadIndex() {
		if s.Name == "a" && (s.Enabled || !s.Reviewed) {
			t.Fatal("a should be off but reviewed")
		}
	}
	if code, _ = skillsUIJSON(t, mux, "POST", "/api/skills/toggle-name", map[string]any{"name": "zzz", "enabled": true}); code != 404 {
		t.Fatalf("missing want 404 got %d", code)
	}
	if code, _ = skillsUIJSON(t, mux, "POST", "/api/skills/toggle-name", map[string]any{"enabled": true}); code != 400 {
		t.Fatalf("empty want 400 got %d", code)
	}
	if code, _ = skillsUIJSON(t, mux, "GET", "/api/skills/toggle-name", nil); code != 405 {
		t.Fatalf("GET want 405 got %d", code)
	}
}

func TestSkillsUICompressExtended(t *testing.T) {
	g, mux := skillsUIGW(t)
	_, m := skillsUIJSON(t, mux, "GET", "/api/compress/stats/extended", nil)
	if m["runs"].(float64) != 0 || m["hint"] == nil || len(m["top_kinds"].([]any)) != 0 {
		t.Fatalf("empty: %v", m)
	}
	rows := []string{
		`{"kind":"a","before":1000,"after":400}`,
		`{"kind":"b","before":500,"after":450}`,
		`{"kind":"c","before":300,"after":0}`,
		`{"kind":"d","before":200,"after":190}`,
		`{"kind":"e","before":100,"after":99}`,
		`{"kind":"f","before":100,"after":100}`,
	}
	if err := os.WriteFile(g.compressLogPath(), []byte(strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, m = skillsUIJSON(t, mux, "GET", "/api/compress/stats/extended", nil)
	base := g.compressStats()
	if m["saved"].(float64) != float64(base["saved"].(int)) || m["runs"].(float64) != 6 {
		t.Fatalf("base mismatch: %v", m)
	}
	top := m["top_kinds"].([]any)
	if len(top) != 5 || top[0].(map[string]any)["kind"] != "a" || top[0].(map[string]any)["saved"].(float64) != 600 {
		t.Fatalf("top: %v", top)
	}
	// saved = 600+50+300+10+1+0 = 961 over 6 runs
	if got := m["avg_saved_per_run"].(float64); got < 160.1 || got > 160.2 {
		t.Fatalf("avg %v", got)
	}
}

func TestSkillsUIQueueSummary(t *testing.T) {
	g, mux := skillsUIGW(t)
	queueMu.Lock()
	queueOnline[g] = func() bool { return false }
	queueMu.Unlock()
	t.Cleanup(func() { queueMu.Lock(); delete(queueOnline, g); queueMu.Unlock() })
	_, m := skillsUIJSON(t, mux, "GET", "/api/queue/summary", nil)
	// empty home: 0 minutes, never null - a list/number field must keep its type on first run
	if m["online"] != false || m["oldest_waiting_minutes"] != float64(0) || m["hint"] == nil {
		t.Fatalf("empty: %v", m)
	}
	old := g.now().Add(-90 * time.Minute).Format(time.RFC3339)
	newer := g.now().Add(-5 * time.Minute).Format(time.RFC3339)
	queueMu.Lock()
	err := g.queueSaveLocked([]queueItem{
		{ID: "1", Created: newer, Path: "/v1/x", Status: "queued"},
		{ID: "2", Created: old, Path: "/v1/x", Status: "queued"},
		{ID: "3", Created: g.now().Add(-500 * time.Minute).Format(time.RFC3339), Path: "/v1/x", Status: "done"},
	})
	queueMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	_, m = skillsUIJSON(t, mux, "GET", "/api/queue/summary", nil)
	mins := m["oldest_waiting_minutes"].(float64)
	if mins < 89 || mins > 91 {
		t.Fatalf("oldest %v", mins)
	}
	c := m["counts"].(map[string]any)
	if c["queued"].(float64) != 2 || c["done"].(float64) != 1 {
		t.Fatalf("counts %v", c)
	}
}
