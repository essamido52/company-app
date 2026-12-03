package app

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestH3EventTrigger(t *testing.T) {
	g := sdTestGW(t)
	clock := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	g.Now = func() time.Time { return clock }
	var ran []string
	old := etRunner
	etRunner = func(g *Gateway, tr etTrigger) string { ran = append(ran, tr.ID); return "ok" }
	defer func() { etRunner = old }()
	m := h3Mux(g)

	if c, o := sdDo(t, m, "GET", "/api/triggers", nil); c != 200 || o["empty"] != true {
		t.Fatalf("empty hint %v", o)
	}
	if c, _ := sdDo(t, m, "POST", "/api/triggers", map[string]any{"id": "a", "kind": "bad", "match": "x", "project": "p1"}); c != 400 {
		t.Fatal("bad kind")
	}
	if c, _ := sdDo(t, m, "POST", "/api/triggers", map[string]any{"id": "a", "kind": "file_change", "match": "[", "project": "p1"}); c != 400 {
		t.Fatal("bad glob")
	}
	// enabled:true on create is ignored: starts off
	sdDo(t, m, "POST", "/api/triggers", map[string]any{"id": "a", "kind": "file_change", "match": "*.go", "project": "p1", "enabled": true})
	_, o := sdDo(t, m, "POST", "/api/triggers/fire", map[string]any{"kind": "file_change", "key": "src/x.go"})
	if len(ran) != 0 || !strings.Contains(string(h3JSON(o)), "skipped") {
		t.Fatalf("disabled must not run: %v %v", ran, o)
	}
	sdDo(t, m, "POST", "/api/triggers", map[string]any{"id": "a", "kind": "file_change", "match": "*.go", "project": "p1", "enabled": true})
	sdDo(t, m, "POST", "/api/triggers/fire", map[string]any{"kind": "file_change", "key": "src/x.go"})
	sdDo(t, m, "POST", "/api/triggers/fire", map[string]any{"kind": "file_change", "key": "src/x.go"})
	if len(ran) != 1 {
		t.Fatalf("dedupe within 60s: %v", ran)
	}
	sdDo(t, m, "POST", "/api/triggers/fire", map[string]any{"kind": "file_change", "key": "src/y.go"})
	if len(ran) != 2 {
		t.Fatalf("different key runs: %v", ran)
	}
	clock = clock.Add(61 * time.Second)
	sdDo(t, m, "POST", "/api/triggers/fire", map[string]any{"kind": "file_change", "key": "src/x.go"})
	if len(ran) != 3 {
		t.Fatalf("after window runs again: %v", ran)
	}
	if c, o := sdDo(t, m, "POST", "/api/triggers/fire", map[string]any{"kind": "webhook", "key": "z"}); c != 200 || o["empty"] != true {
		t.Fatal("no match hint")
	}
	if c, _ := sdDo(t, m, "GET", "/api/triggers/fire", nil); c != 405 {
		t.Fatal("fire needs POST")
	}
	b, err := os.ReadFile(g.etLogPath())
	if err != nil || strings.Count(string(b), "\n") != 5 || !strings.Contains(string(b), "duplicate") {
		t.Fatalf("log: %v %s", err, b)
	}
	if c, _ := sdDo(t, m, "DELETE", "/api/triggers?id=a", nil); c != 200 {
		t.Fatal("delete")
	}
	if c, _ := sdDo(t, m, "DELETE", "/api/triggers?id=a", nil); c != 404 {
		t.Fatal("delete 404")
	}
	if !etMatches(etTrigger{Kind: "webhook", Match: "h"}, "webhook", "h") || etMatches(etTrigger{Kind: "webhook", Match: "h"}, "git_push", "h") {
		t.Fatal("match")
	}
}
