package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func stuckReq(t *testing.T, g *Gateway, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	g.registerStuckDetect(mux)
	b, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(method, path, bytes.NewReader(b)))
	return w
}

func TestStuckDetectRepeat(t *testing.T) {
	s := []stuckStep{{"read", "a.go", ""}, {"edit", "a.go", ""}, {"edit", "a.go", ""}, {"Edit", " a.go", ""}, {"edit", "a.go", ""}}
	v := detectStuck(s)
	if v.Verdict != "stuck" || v.Kind != "repeat" || v.Count != 4 || v.Suggestion != "change_approach" {
		t.Fatalf("%+v", v)
	}
	if detectStuck(s[:4]).Verdict != "ok" {
		t.Fatal("3 repeats must be ok")
	}
}

func TestStuckDetectError(t *testing.T) {
	s := []stuckStep{{"a", "x", "boom"}, {"b", "y", "boom"}, {"c", "z", "boom"}}
	v := detectStuck(s)
	if v.Kind != "error" || v.Count != 3 || !strings.Contains(v.Reason, "boom") {
		t.Fatalf("%+v", v)
	}
	if detectStuck([]stuckStep{{"a", "x", "e1"}, {"b", "y", "boom"}, {"c", "z", "boom"}}).Verdict != "ok" {
		t.Fatal("2 equal errors must be ok")
	}
	if detectStuck([]stuckStep{{"a", "x", "boom"}, {"b", "y", "boom"}, {"c", "z", ""}, {"d", "q", "boom"}}).Verdict != "ok" {
		t.Fatal("broken run must reset")
	}
}

func TestStuckDetectStopAndEmpty(t *testing.T) {
	var s []stuckStep
	for i := 0; i < 8; i++ {
		s = append(s, stuckStep{"run", "t", ""})
	}
	if v := detectStuck(s); v.Suggestion != "stop" {
		t.Fatalf("%+v", v)
	}
	if detectStuck(nil).Verdict != "ok" {
		t.Fatal("empty")
	}
}

func TestStuckDetectHTTP(t *testing.T) {
	g := testGW(t)
	w := stuckReq(t, g, "GET", "/api/stuck/status", nil)
	if !strings.Contains(w.Body.String(), "hint") {
		t.Fatal(w.Body.String())
	}
	w = stuckReq(t, g, "POST", "/api/stuck/check", map[string]any{"steps": []stuckStep{{"e", "f", ""}, {"e", "f", ""}, {"e", "f", ""}, {"e", "f", ""}}})
	var v stuckVerdict
	json.Unmarshal(w.Body.Bytes(), &v)
	if v.Verdict != "stuck" {
		t.Fatal(w.Body.String())
	}
	w = stuckReq(t, g, "GET", "/api/stuck/status", nil)
	if !strings.Contains(w.Body.String(), `"checks":1`) {
		t.Fatal(w.Body.String())
	}
	if stuckReq(t, g, "GET", "/api/stuck/check", nil).Code != 405 {
		t.Fatal("GET must be 405")
	}
}
