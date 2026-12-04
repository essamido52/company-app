package app

// A24 part 2: new free models come only from a provider's public list, only on the button,
// with the source and time; nothing is added, nothing is deleted, no key is sent.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func nfServer(t *testing.T, body *atomic.Value, code *atomic.Int32, auth *atomic.Value) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth.Store(r.Header.Get("Authorization"))
		if c := code.Load(); c != 0 {
			w.WriteHeader(int(c))
			return
		}
		w.Write([]byte(body.Load().(string)))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestNewFreeFindsOnlyUnknownFreeModelsAndSendsNoKey(t *testing.T) {
	var body, auth atomic.Value
	var code atomic.Int32
	auth.Store("")
	body.Store(`{"data":[{"id":"a/known:free"},{"id":"b/new:free"},{"id":"c/paid","pricing":{"prompt":"0.1","completion":"0.2"}},{"id":"d/zero","pricing":{"prompt":"0","completion":"0"}}]}`)
	srv := nfServer(t, &body, &code, &auth)
	g := testGW(t)
	g.Models = map[string][]string{"openrouter": {"a/known:free"}}

	st := g.nfRefresh(srv.URL)
	if st.LastErr != "" || st.Last == "" {
		t.Fatalf("a readable list must be recorded with its time: %+v", st)
	}
	if auth.Load().(string) != "" {
		t.Fatal("no key may leave the program on a public list read")
	}
	if _, ok := st.Items["openrouter|b/new:free"]; !ok {
		t.Fatalf("a new free model must be a candidate: %+v", st.Items)
	}
	if _, ok := st.Items["openrouter|d/zero"]; !ok {
		t.Fatal("a model the list prices at zero is free")
	}
	if _, ok := st.Items["openrouter|a/known:free"]; ok {
		t.Fatal("a model the program already knows is not a discovery")
	}
	if _, ok := st.Items["openrouter|c/paid"]; ok {
		t.Fatal("a paid model must never be a candidate")
	}
	if c := st.Items["openrouter|b/new:free"]; c.Source != srv.URL || c.FirstSeen == "" {
		t.Fatalf("every candidate carries its source and time: %+v", c)
	}
}

func TestNewFreeKeepsWhatLeftAndChangesNothingOnAFailedRead(t *testing.T) {
	var body, auth atomic.Value
	var code atomic.Int32
	body.Store(`{"data":[{"id":"b/new:free"}]}`)
	srv := nfServer(t, &body, &code, &auth)
	g := testGW(t)
	g.nfRefresh(srv.URL)

	body.Store(`{"data":[{"id":"z/other:free"}]}`)
	st := g.nfRefresh(srv.URL)
	if c := st.Items["openrouter|b/new:free"]; c == nil || c.State != "gone" {
		t.Fatalf("a model no longer listed is marked gone and kept: %+v", st.Items)
	}

	code.Store(500)
	before := g.nfLoad()
	st = g.nfRefresh(srv.URL)
	if st.LastErr == "" {
		t.Fatal("a failed read must say so")
	}
	if len(st.Items) != len(before.Items) || st.Items["openrouter|z/other:free"].State != "new" || st.Last != before.Last {
		t.Fatalf("a failed read must change no candidate and not move the scan time: %+v", st)
	}
}

func TestNewFreeEndpointsAreButtonOnly(t *testing.T) {
	var body, auth atomic.Value
	var code atomic.Int32
	body.Store(`{"data":[{"id":"b/new:free"}]}`)
	srv := nfServer(t, &body, &code, &auth)
	g := testGW(t)
	g.nfURL = srv.URL
	mux := http.NewServeMux()
	g.registerNewFree(mux)

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/newfree/refresh", nil))
	if w.Code != 405 {
		t.Fatalf("a GET must never trigger an outbound read: %d", w.Code)
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/newfree/refresh", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatalf("the button read must work: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/newfree", nil))
	if !strings.Contains(w.Body.String(), "b/new:free") || !strings.Contains(w.Body.String(), "last_scan") {
		t.Fatalf("the stored candidates must be served with their time: %s", w.Body.String())
	}
}
