package app

// A47 (A24 part 2): new free models come from the provider's own public list, on the
// button only, with no key, and nothing is added or deleted: a model that stops being
// listed is marked gone and kept, and a failed read changes nothing.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func nfListServer(t *testing.T, hits *int32, withKey *bool, body func() string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		if r.Header.Get("Authorization") != "" {
			*withKey = true
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(body()))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func nfGateway(t *testing.T, url string) *Gateway {
	t.Helper()
	g := testGW(t)
	g.updateSrcOverride = true
	g.nfURL = url
	return g
}

func nfItems(t *testing.T, g *Gateway) map[string]nfCandidate {
	t.Helper()
	w := capGet(t, g, "/api/newfree")
	if w.Code != 200 {
		t.Fatalf("GET /api/newfree: %d %s", w.Code, w.Body.String())
	}
	var out struct {
		Items []nfCandidate `json:"items"`
	}
	if json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatal("bad body")
	}
	m := map[string]nfCandidate{}
	for _, it := range out.Items {
		m[it.Model] = it
	}
	return m
}

func TestNewFreeFindsOnlyUnknownFreeModelsAndSendsNoKey(t *testing.T) {
	var hits int32
	sentKey := false
	srv := nfListServer(t, &hits, &sentKey, func() string {
		return `{"data":[
			{"id":"known-model:free"},
			{"id":"brand-new:free","pricing":{"prompt":"0","completion":"0"}},
			{"id":"paid-model","pricing":{"prompt":"0.000001","completion":"0.000002"}}
		]}`
	})
	g := nfGateway(t, srv.URL)
	g.Models["openrouter"] = []string{"known-model:free"}

	if w := call(g, "/api/newfree/refresh", map[string]any{}); w.Code != 200 {
		t.Fatalf("refresh: %d %s", w.Code, w.Body.String())
	}
	items := nfItems(t, g)
	if _, ok := items["brand-new:free"]; !ok {
		t.Fatalf("A47: the unknown free model must be recorded: %+v", items)
	}
	if _, ok := items["known-model:free"]; ok {
		t.Fatal("A47: a model the program already knows is not a discovery")
	}
	if _, ok := items["paid-model"]; ok {
		t.Fatal("A47: a paid model must never be listed as free")
	}
	if sentKey {
		t.Fatal("A47: no key may be sent to the public list")
	}
	if it := items["brand-new:free"]; it.Source == "" || it.FirstSeen == "" || it.State != "new" {
		t.Fatalf("A47: a candidate carries its source and the time it was seen: %+v", it)
	}
}

func TestNewFreeKeepsWhatLeftAndChangesNothingOnAFailedRead(t *testing.T) {
	var hits int32
	sentKey := false
	list := `{"data":[{"id":"a:free"},{"id":"b:free"}]}`
	srv := nfListServer(t, &hits, &sentKey, func() string { return list })
	g := nfGateway(t, srv.URL)
	call(g, "/api/newfree/refresh", map[string]any{})
	if len(nfItems(t, g)) != 2 {
		t.Fatal("A47: both free models must be recorded first")
	}

	// b disappears from the list: it is marked gone, not deleted
	list = `{"data":[{"id":"a:free"}]}`
	call(g, "/api/newfree/refresh", map[string]any{})
	items := nfItems(t, g)
	if items["b:free"].State != "gone" {
		t.Fatalf("A47: a model that stopped being listed must be marked gone and kept: %+v", items["b:free"])
	}
	if items["a:free"].State != "new" {
		t.Fatalf("A47: a model still listed stays new: %+v", items["a:free"])
	}

	// a failed read changes nothing except the error
	before := items["a:free"].LastSeen
	srv.Close()
	w := call(g, "/api/newfree/refresh", map[string]any{})
	if w.Code != 200 {
		t.Fatalf("A47: a failed read is still a 200 with an error: %d", w.Code)
	}
	after := nfItems(t, g)
	if after["a:free"].LastSeen != before || after["a:free"].State != "new" {
		t.Fatalf("A47: a failed read must not change a candidate: before=%+v after=%+v", before, after["a:free"])
	}
	if after["b:free"].State != "gone" {
		t.Fatal("A47: a failed read must not resurrect or delete anything")
	}
}

func TestNewFreeEndpointsAreButtonOnly(t *testing.T) {
	var hits int32
	sentKey := false
	srv := nfListServer(t, &hits, &sentKey, func() string { return `{"data":[{"id":"a:free"}]}` })
	g := nfGateway(t, srv.URL)

	nfItems(t, g)
	nfItems(t, g)
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatalf("A47: reading the page must never go out on its own, the list was fetched %d times", hits)
	}
	if w := capGet(t, g, "/api/newfree/refresh"); w.Code != 405 {
		t.Fatalf("A47: refresh is POST only, got %d", w.Code)
	}
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatal("A47: a GET on refresh must not fetch either")
	}
	call(g, "/api/newfree/refresh", map[string]any{})
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("A47: the button fetches exactly once, got %d", hits)
	}
}
