package app

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStreamD_ProviderIcons(t *testing.T) {
	for in, want := range map[string]string{"Groq": "GR", "Open Router": "OR", "google-gemini": "GG", "x": "X", "": "?"} {
		if got := sdInitials(in); got != want {
			t.Errorf("%q: %q want %q", in, got, want)
		}
	}
	a, b := sdIconFor("groq", "Groq"), sdIconFor("groq", "Groq")
	if a != b || !strings.HasPrefix(a.BG, "#") || len(a.BG) != 7 || (a.FG != "#ffffff" && a.FG != "#111111") {
		t.Fatalf("%+v", a)
	}
	if sdIconFor("groq", "").Initials != "GR" {
		t.Fatal("falls back to id")
	}
	svg := sdIconFor("a<b", "<script>").SVG()
	if strings.Contains(svg, "<script>") || !strings.HasPrefix(svg, "<svg") {
		t.Fatalf("svg must escape: %s", svg)
	}
	g := sdTestGW(t)
	g.Providers = []Provider{{ID: "groq", Name: "Groq"}}
	m := sdMux(g)
	rec := httptest.NewRecorder()
	m.ServeHTTP(rec, httptest.NewRequest("GET", "/api/d/provider-icon.svg?id=groq", nil))
	if rec.Header().Get("Content-Type") != "image/svg+xml" || !strings.Contains(rec.Body.String(), ">GR<") {
		t.Fatal(rec.Body.String())
	}
	if _, o := sdDo(t, m, "GET", "/api/d/provider-icons", nil); o["icons"] == nil || len(o["icons"].([]any)) != 1 {
		t.Fatal("list")
	}
}
