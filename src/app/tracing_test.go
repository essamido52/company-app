package app

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestStreamETracing(t *testing.T) {
	g := testGW(t)
	for i := 0; i < 3; i++ {
		tr := g.StartTrace("p")
		tr.Span("prompt_build", time.Now().Add(-5*time.Millisecond), nil, map[string]string{"chars": "10"})
		tr.Span("attempt", time.Now(), errors.New("429"), nil)
		var err error
		if i == 2 {
			err = errors.New("fail")
		}
		tr.End("m1", err)
	}
	ts := g.readTraces(10)
	if len(ts) != 3 || len(ts[0].Spans) != 2 || ts[0].Spans[1].Status != "error" || ts[0].Status != "error" {
		t.Fatalf("%+v", ts)
	}
	s := summarizeTraces(ts)
	if s.Traces != 3 || s.Errors != 1 || s.ByModel["m1"] != 3 || s.SpanAvgMs["prompt_build"] < 4 {
		t.Fatalf("%+v", s)
	}
	mux := http.NewServeMux()
	g.registerStreamE(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/traces?limit=2", nil))
	if rec.Code != 200 || strings.Count(rec.Body.String(), `"id":"tr-`) != 2 {
		t.Fatal(rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/traces/summary", nil))
	if !strings.Contains(rec.Body.String(), `"traces":3`) {
		t.Fatal(rec.Body.String())
	}
	if _, err := os.Stat(g.tracesPath()); err != nil {
		t.Fatal(err)
	}
}

func TestStreamETracingEmpty(t *testing.T) {
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerStreamE(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/traces/summary", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "hint") {
		t.Fatal(rec.Body.String())
	}
}
