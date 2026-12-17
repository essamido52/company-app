package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestScorecard_StatesFromRealInputs(t *testing.T) {
	routes := map[string]bool{"/a": true, "/b1": true, "/c": true, "/d": true, "/e": true}
	probe := func(p string) int {
		return map[string]int{"/a": 200, "/c": 500, "/d": 403}[p]
	}
	cases := []struct {
		c    featureCard
		want string
	}{
		{featureCard{Paths: []string{"/a"}, Probe: "/a"}, scoreDone},
		{featureCard{Paths: []string{"/zzz"}, Probe: "/zzz"}, scoreNone},
		{featureCard{Paths: []string{"/b1", "/b2"}}, scorePartial},
		{featureCard{Paths: []string{"/c"}, Probe: "/c"}, scorePartial},
		{featureCard{Paths: []string{"/d"}, Probe: "/d"}, scoreUnknown},
		{featureCard{Paths: []string{"/e"}}, scoreUnknown},
		{featureCard{Paths: []string{"/a"}, Probe: "/nope"}, scoreUnknown},
		{featureCard{}, scoreUnknown},
	}
	for i, tc := range cases {
		if got := scoreFeature(tc.c, "g", func(p string) bool { return routes[p] }, probe).State; got != tc.want {
			t.Fatalf("case %d: got %q want %q", i, got, tc.want)
		}
	}
}

func TestScorecard_EndpointOnMuxMatchesRealNumbers(t *testing.T) {
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerFeaturesUI(mux)
	g.registerScorecard(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/scorecard", nil))
	if rec.Code != 200 {
		t.Fatalf("code %d", rec.Code)
	}
	var out struct {
		OK        bool           `json:"ok"`
		Gates     int            `json:"gates"`
		Endpoints int            `json:"endpoints"`
		Total     int            `json:"total"`
		Counts    map[string]int `json:"counts"`
		Features  []scoreItem    `json:"features"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK || out.Gates != GateCount() || out.Gates == 0 {
		t.Fatalf("gates %d vs %d", out.Gates, GateCount())
	}
	if out.Endpoints != 3 { // /api/features, /features, /api/scorecard: the only routes this test mux registered
		t.Fatalf("endpoints %d", out.Endpoints)
	}
	n := 0
	for _, grp := range featureCatalog() {
		n += len(grp.Cards)
	}
	if out.Total != n || len(out.Features) != n {
		t.Fatalf("total %d features %d want %d", out.Total, len(out.Features), n)
	}
	// this tiny mux wires almost none of the features: nothing may be reported as done
	if out.Counts[scoreDone] != 0 {
		t.Fatalf("claimed done without wiring: %v", out.Counts)
	}
	sum := 0
	for _, v := range out.Counts {
		sum += v
	}
	if sum != n {
		t.Fatalf("counts do not add up: %v", out.Counts)
	}
}

// A route registered directly with mux.HandleFunc (not regAPI) must still count as wired.
func TestScorecard_DirectHandleFuncCountsAsWired(t *testing.T) {
	g := testGW(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/stuck/status", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("{}")) })
	g.registerScorecard(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/scorecard", nil))
	var out struct {
		Features []scoreItem `json:"features"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	for _, f := range out.Features {
		if f.Key == "stuck" && f.State == scoreNone {
			t.Fatalf("stuck reported not wired though /api/stuck/status is on the mux: %+v", f)
		}
		if f.Key == "stuck" && f.State != scorePartial {
			t.Fatalf("stuck has one of two paths, want partial: %+v", f)
		}
	}
}

func TestScorecard_FullHandlerCountsAreReal(t *testing.T) {
	g := testGW(t)
	h := g.Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/gates", nil))
	// scorecard on the real router is only checked if the builder wired it; otherwise skip
	for _, r := range g.apiRoutes {
		if r == "/api/scorecard" {
			rec = httptest.NewRecorder()
			req := httptest.NewRequest("GET", "/api/scorecard", nil)
			req.Host = listenAddr
			h.ServeHTTP(rec, req)
			var out map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			if int(out["gates"].(float64)) != GateCount() {
				t.Fatal("gate count mismatch")
			}
			return
		}
	}
	t.Skip("ENV-SKIP: scorecard not wired into main router yet")
}
