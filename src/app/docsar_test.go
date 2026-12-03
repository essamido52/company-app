package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// docsTestMux has only the docs route, so these tests do not depend on main.go.
func docsTestMux(t *testing.T) (*Gateway, *http.ServeMux) {
	t.Helper()
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerDocsAr(mux)
	return g, mux
}

// docsUnrouted tells the mux's own "no such route" answer from a handler that
// answers 404 on purpose (for example a project that does not exist yet).
func docsUnrouted(rec *httptest.ResponseRecorder) bool {
	return rec.Code == 404 && strings.HasPrefix(rec.Body.String(), "404 page not found")
}

type docsResp struct {
	OK     bool       `json:"ok"`
	Lang   string     `json:"lang"`
	Count  int        `json:"count"`
	Groups []docGroup `json:"groups"`
	Entry  *docEntry  `json:"entry"`
}

func docsGet(t *testing.T, mux http.Handler, target string) (*httptest.ResponseRecorder, docsResp) {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, localReq("GET", "http://127.0.0.1:8787"+target, nil))
	var out docsResp
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

// Every feature card in the hub has an example, and every example has no stray key.
func TestDocsArCoversEveryFeature(t *testing.T) {
	cards := map[string]featureCard{}
	for _, grp := range featureCatalog() {
		for _, c := range grp.Cards {
			cards[c.Key] = c
			s, ok := docSpecs[c.Key]
			if !ok {
				t.Fatalf("feature %q has no documentation example", c.Key)
			}
			found := s.Path == c.Probe
			for _, p := range c.Paths {
				if p == s.Path {
					found = true
				}
			}
			if !found {
				t.Fatalf("example for %q uses %q which is not one of the feature's endpoints", c.Key, s.Path)
			}
		}
	}
	for k := range docSpecs {
		if _, ok := cards[k]; !ok {
			t.Fatalf("example %q does not match any feature in the hub", k)
		}
	}
}

func TestDocsArEndpointShape(t *testing.T) {
	_, mux := docsTestMux(t)
	rec, out := docsGet(t, mux, "/api/docs/ar")
	if rec.Code != 200 || !out.OK || out.Lang != "ar" {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("content type %q", rec.Header().Get("Content-Type"))
	}
	n := 0
	for _, dg := range out.Groups {
		for _, e := range dg.Entries {
			n++
			if e.Name == "" || e.What == "" || e.Endpoint == "" || e.Example == "" || e.ExampleCurl == "" || e.Method == "" {
				t.Fatalf("incomplete entry %+v", e)
			}
			if !strings.Contains(e.Example, e.Endpoint) || !strings.Contains(e.ExampleCurl, e.Endpoint) {
				t.Fatalf("example of %q does not call its endpoint %q", e.Key, e.Endpoint)
			}
		}
	}
	if n != out.Count || n < 20 {
		t.Fatalf("count %d, entries %d", out.Count, n)
	}
	// the example host follows the address the request came in on
	if !strings.Contains(rec.Body.String(), "http://127.0.0.1:8787/api/stuck/status") && !strings.Contains(rec.Body.String(), "http://127.0.0.1:8787/api/stuck/check") {
		t.Fatalf("examples do not use the request host")
	}
}

func TestDocsArSingleEntryAndErrors(t *testing.T) {
	_, mux := docsTestMux(t)
	rec, out := docsGet(t, mux, "/api/docs/ar?key=stuck")
	if rec.Code != 200 || out.Entry == nil || out.Entry.Key != "stuck" || out.Entry.Method != "POST" {
		t.Fatalf("single entry: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := docsGet(t, mux, "/api/docs/ar?key=nope"); rec.Code != 404 {
		t.Fatalf("unknown key gave %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, localReq("POST", "http://127.0.0.1:8787/api/docs/ar", nil))
	if rec.Code != 405 {
		t.Fatalf("POST gave %d", rec.Code)
	}
	// a hostile Host header must not end up inside the copy-paste examples
	rec = httptest.NewRecorder()
	req := localReq("GET", "http://127.0.0.1:8787/api/docs/ar", nil)
	req.Host = `evil.test" ; rm -rf /`
	mux.ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), "evil.test") {
		t.Fatalf("unsafe host leaked into examples")
	}
}

// Every documented endpoint is really served by this binary's own routes, and the
// documented method is accepted (not 404 / 405).
func TestDocsArExamplesHitRealRoutes(t *testing.T) {
	g := testGW(t)
	real := g.Handler() // registers every route of this binary and fills g.apiRoutes
	regd := map[string]bool{}
	for _, p := range g.apiRoutes {
		regd[p] = true
	}
	// Routes added with mux.HandleFunc directly are not in apiRoutes, so they are
	// probed with a GET: an unrouted path gets the mux's plain 404 text, a routed one
	// never does (POST-only handlers answer 405, missing arguments 200/400).
	served := func(path string) bool {
		if regd[path] {
			return true
		}
		rec := httptest.NewRecorder()
		real.ServeHTTP(rec, localReq("GET", "http://127.0.0.1:8787"+path, nil))
		return !docsUnrouted(rec)
	}
	// examples that reach the network or do heavy work are checked for the route only
	routeOnly := map[string]bool{"update": true, "docslookup": true, "websearch": true,
		"selfreview": true, "bench": true, "accounts": true}
	for _, dg := range docsCatalog("http://127.0.0.1:8787") {
		for _, e := range dg.Entries {
			if !served(e.Endpoint) {
				t.Fatalf("%q documents %q but nothing serves it", e.Key, e.Endpoint)
			}
			for _, p := range e.Paths {
				if !served(p) {
					t.Fatalf("%q lists %q but nothing serves it", e.Key, p)
				}
			}
			if routeOnly[e.Key] {
				continue
			}
			s := docSpecs[e.Key]
			u, err := url.Parse(docsURL("http://127.0.0.1:8787", s))
			if err != nil {
				t.Fatalf("%q: bad example url: %v", e.Key, err)
			}
			if s.Body != "" && !json.Valid([]byte(s.Body)) {
				t.Fatalf("%q: example body is not valid JSON", e.Key)
			}
			rec := httptest.NewRecorder()
			req := localReq(s.Method, u.String(), strings.NewReader(s.Body))
			if s.Body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			real.ServeHTTP(rec, req)
			if docsUnrouted(rec) || rec.Code == 405 || rec.Code >= 500 {
				t.Fatalf("%q: example answered %d: %s", e.Key, rec.Code, rec.Body.String())
			}
		}
	}
}

// The stuck example is a real loop, so the worked example must say "stuck".
func TestDocsArStuckExampleIsReal(t *testing.T) {
	g := testGW(t)
	s := docSpecs["stuck"]
	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, localReq("POST", "http://127.0.0.1:8787"+s.Path, strings.NewReader(s.Body)))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"stuck"`) {
		t.Fatalf("stuck example gave %d %s", rec.Code, rec.Body.String())
	}
}
