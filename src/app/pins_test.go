package app

import (
	"testing"
)

func TestStreamCPinsAddListDelete(t *testing.T) {
	g := testGW(t)
	code, out := scPost(t, g, "/api/pins", map[string]any{"project": "pinproj", "text": "القرار: نستخدم Go", "author": "أنا"})
	if code != 200 || out["ok"] != true {
		t.Fatalf("add: %d %v", code, out)
	}
	pin, _ := out["pin"].(map[string]any)
	id, _ := pin["id"].(string)
	if id == "" {
		t.Fatalf("no pin id: %v", out)
	}
	code, out = scGet(t, g, "/api/pins?project=pinproj")
	if code != 200 || out["count"] != float64(1) {
		t.Fatalf("list: %d %v", code, out)
	}
	code, out = scPost(t, g, "/api/pins", map[string]any{"project": "pinproj", "delete": id})
	if code != 200 {
		t.Fatalf("delete: %d %v", code, out)
	}
	code, out = scGet(t, g, "/api/pins?project=pinproj")
	if out["count"] != float64(0) {
		t.Fatalf("pin not removed: %v", out)
	}
	if out["hint"] == nil {
		t.Fatal("empty list should carry a neutral hint")
	}
}

func TestStreamCPinsLimits(t *testing.T) {
	g := testGW(t)
	code, _ := scPost(t, g, "/api/pins", map[string]any{"project": "../bad", "text": "x"})
	if code != 400 {
		t.Fatalf("bad project should be refused, code = %d", code)
	}
	code, _ = scPost(t, g, "/api/pins", map[string]any{"project": "p1", "text": "  "})
	if code != 400 {
		t.Fatalf("empty pin text should be refused, code = %d", code)
	}
	all := map[string][]scPin{}
	for i := 0; i < 60; i++ {
		scPinAdd(all, "p1", "نص", "", g.now())
	}
	if len(all["p1"]) != 50 {
		t.Fatalf("pins kept = %d, want 50", len(all["p1"]))
	}
}
