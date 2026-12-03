package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func archCall(g *Gateway, method, path, body string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	g.registerArchSplit(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(method, path, bytes.NewReader([]byte(body))))
	return w
}

func archGW(t *testing.T, models []string) *Gateway {
	g := testGW(t)
	setup(g, []Provider{{ID: "p", Enabled: true}}, []Account{{ID: "a", Provider: "p", Enabled: true}}, map[string][]string{"p": models})
	g.Tiers = []TierRule{{Match: "^big", Tier: 1}, {Match: "^mid", Tier: 2}, {Match: "^small", Tier: 3}}
	return g
}

func TestArchSplitPick(t *testing.T) {
	// tier 3 is not a fallback for code any more: the editor is the cheapest
	// strong model, so mid-1 (tier 2), never small-1 (tier 3)
	g := archGW(t, []string{"small-1", "big-1", "mid-1"})
	a, e, _ := g.archPick()
	if a == nil || e == nil || a.Model != "big-1" || e.Model != "mid-1" {
		t.Fatalf("%+v %+v", a, e)
	}
}

func TestArchSplitSingleAndNone(t *testing.T) {
	g := archGW(t, []string{"big-1"})
	a, e, h := g.archPick()
	if a.Model != "big-1" || e.Model != "big-1" || h == "" {
		t.Fatalf("%+v %+v %q", a, e, h)
	}
	g = archGW(t, nil)
	a, e, h = g.archPick()
	if a != nil || e != nil || h == "" {
		t.Fatal("expected neutral hint")
	}
}

func TestArchSplitHTTP(t *testing.T) {
	g := archGW(t, []string{"big-1", "mid-1"})
	if archCall(g, "POST", "/api/archsplit/plan", `{"task":"  "}`).Code != 400 {
		t.Fatal("empty task must be 400")
	}
	w := archCall(g, "POST", "/api/archsplit/plan", `{"task":"ضيف زرار تصدير"}`)
	var p archPlan
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || p.Architect.Model != "big-1" || p.Editor.Model != "mid-1" {
		t.Fatalf("%v %s", err, w.Body.String())
	}
	if !strings.Contains(p.ArchitectPrompt, "ضيف زرار تصدير") || !strings.Contains(p.ArchitectPrompt, "معايير القبول") || !strings.Contains(p.EditorPrompt, "{{step}}") {
		t.Fatal("prompts incomplete")
	}
	if !strings.Contains(archCall(g, "GET", "/api/archsplit/status", "").Body.String(), `"plans":1`) {
		t.Fatal("status")
	}
	if strings.Contains(p.ArchitectPrompt+p.EditorPrompt, "—") {
		t.Fatal("emdash")
	}
}
