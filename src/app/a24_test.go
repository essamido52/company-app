package app

// A24 part 1: what happened to each model is recorded with its time, from the provider's
// own list and from real answers. Nothing is guessed and nothing is deleted.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func mhFake(t *testing.T, body *atomic.Value) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Write([]byte(body.Load().(string)))
			return
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"x"}}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func mhGW(t *testing.T, base string) *Gateway {
	t.Helper()
	g := testGW(t)
	setup(g, []Provider{{ID: "custom", Name: "Custom", Enabled: true, BaseURL: base}},
		[]Account{{ID: "a1", Provider: "custom", Key: "k", Enabled: true}},
		map[string][]string{"custom": {"m-1", "m-2"}})
	return g
}

func mhFind(g *Gateway, model string) (mhModel, bool) {
	for _, it := range g.mhItems() {
		if it.Model == model {
			return it, true
		}
	}
	return mhModel{}, false
}

func TestModelHealthRecordsPresentMissingBack(t *testing.T) {
	var body atomic.Value
	body.Store(`{"data":[{"id":"m-1"},{"id":"m-2"}]}`)
	srv := mhFake(t, &body)
	g := mhGW(t, srv.URL)

	d := g.mhRefresh("test")
	if len(d.Added) != 2 {
		t.Fatalf("both models must be recorded as added: %+v", d)
	}
	for _, m := range []string{"m-1", "m-2"} {
		it, ok := mhFind(g, m)
		if !ok || it.State != "present" || it.LastSeen == "" {
			t.Fatalf("%s must be present with a time: %+v", m, it)
		}
	}
	// the provider stops listing m-2
	body.Store(`{"data":[{"id":"m-1"}]}`)
	d = g.mhRefresh("test")
	if len(d.Missing) != 1 || !strings.Contains(d.Missing[0], "m-2") {
		t.Fatalf("m-2 must be recorded as missing: %+v", d)
	}
	it, ok := mhFind(g, "m-2")
	if !ok {
		t.Fatal("a missing model must stay in the record, never deleted")
	}
	if it.State != "missing" || it.ChangedAt == "" || it.LastSeen == "" {
		t.Fatalf("a missing model must carry the time it changed and when it was last seen: %+v", it)
	}
	// and it comes back
	body.Store(`{"data":[{"id":"m-1"},{"id":"m-2"}]}`)
	d = g.mhRefresh("test")
	if len(d.Back) != 1 {
		t.Fatalf("a model that is listed again must be recorded as back: %+v", d)
	}
	it, _ = mhFind(g, "m-2")
	if it.State != "present" || it.FirstSeen == "" {
		t.Fatalf("a model that came back keeps its history: %+v", it)
	}
	// the record survives a restart
	var stored mhState
	if err := readJSON(g.mhPath(), &stored); err != nil || len(stored.Items) != 2 || stored.LastScan == "" {
		t.Fatalf("the record must be stored: %v %+v", err, stored)
	}
}

func TestModelHealthMarksPaidAndRecordsRealFailures(t *testing.T) {
	var body atomic.Value
	body.Store(`{"data":[{"id":"m-1"},{"id":"m-2"}]}`)
	srv := mhFake(t, &body)
	g := mhGW(t, srv.URL)
	g.mhRefresh("test")

	// a model that a real answer said costs money
	g.mu.Lock()
	p := g.Providers[0]
	g.mu.Unlock()
	g.blockPaid(p, "m-2", "402 insufficient credits")
	d := g.mhRefresh("test")
	if len(d.Paid) != 1 {
		t.Fatalf("a blocked paid model must be recorded as paid: %+v", d)
	}
	it, _ := mhFind(g, "m-2")
	if it.State != "paid" || it.LastFail == "" || it.Fails == 0 {
		t.Fatalf("paid must carry the time and the real failure: %+v", it)
	}

	// a real 400 from the provider on a model is recorded as a failure, not as "gone"
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Write([]byte(`{"data":[{"id":"m-1"}]}`))
			return
		}
		w.WriteHeader(400)
		w.Write([]byte(`{"error":"model unavailable"}`))
	}))
	defer bad.Close()
	g2 := mhGW(t, bad.URL)
	g2.mhRefresh("test")
	b, _ := json.Marshal(map[string]any{"model": "m-1", "messages": []map[string]string{{"role": "user", "content": "x"}}})
	g2.Proxy(httptest.NewRecorder(), httptest.NewRequest("POST", "http://127.0.0.1/v1/chat/completions", bytes.NewReader(b)))
	it2, ok := mhFind(g2, "m-1")
	if !ok || it2.LastFail == "" || it2.Fails == 0 {
		t.Fatalf("a real 400 must be recorded with its time: %+v", it2)
	}
	if it2.State != "present" {
		t.Fatalf("one failure is not proof the model is gone: %+v", it2)
	}
}

// A provider whose list cannot be read changes nothing: no model is marked missing because
// the network was down.
func TestModelHealthSkipsUnreadableProvider(t *testing.T) {
	var body atomic.Value
	body.Store(`{"data":[{"id":"m-1"}]}`)
	srv := mhFake(t, &body)
	g := mhGW(t, srv.URL)
	g.mhRefresh("test")
	// now the provider answers 500 on its list
	fail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		w.Write([]byte(`{"error":"boom"}`))
	}))
	defer fail.Close()
	g.mu.Lock()
	g.Providers[0].BaseURL = fail.URL
	g.mu.Unlock()
	d := g.mhRefresh("test")
	if len(d.Missing) != 0 {
		t.Fatalf("an unreadable list must not mark anything missing: %+v", d)
	}
	it, _ := mhFind(g, "m-1")
	if it.State != "present" {
		t.Fatalf("the model stays as it was: %+v", it)
	}
	g.mhMu.Lock()
	unread := append([]string(nil), g.mh.Unread...)
	g.mhMu.Unlock()
	if len(unread) != 1 || unread[0] != "custom" {
		t.Fatalf("the unread provider must be reported: %v", unread)
	}
}

func TestModelHealthEndpointReportsStored(t *testing.T) {
	var body atomic.Value
	body.Store(`{"data":[{"id":"m-1"}]}`)
	srv := mhFake(t, &body)
	g := mhGW(t, srv.URL)
	g.mhRefresh("first run")
	hs := httptest.NewServer(g.Handler())
	defer hs.Close()

	resp, err := hs.Client().Get(hs.URL + "/api/modelhealth")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	json.NewDecoder(resp.Body).Decode(&m)
	resp.Body.Close()
	if at, _ := m["last_scan"].(string); at == "" {
		t.Fatalf("the endpoint must report the last scan time: %v", m)
	}
	if items, _ := m["items"].([]any); len(items) != 1 {
		t.Fatalf("the stored items must be reported: %v", m["items"])
	}
	// the refresh endpoint is a POST and reads again
	if r2, _ := hs.Client().Get(hs.URL + "/api/modelhealth/refresh"); r2.StatusCode != 405 {
		t.Fatalf("a GET on the refresh endpoint must be refused, got %d", r2.StatusCode)
	}
	body.Store(`{"data":[{"id":"m-1"},{"id":"m-2"}]}`)
	r3, err := hs.Client().Post(hs.URL+"/api/modelhealth/refresh", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	json.NewDecoder(r3.Body).Decode(&out)
	r3.Body.Close()
	if ok, _ := out["ok"].(bool); !ok {
		t.Fatalf("the refresh must run: %v", out)
	}
	if diff, _ := out["diff"].(map[string]any); diff == nil {
		t.Fatalf("the refresh must report what changed: %v", out)
	}
	if _, ok := mhFind(g, "m-2"); !ok {
		t.Fatal("the model added by the refresh must be recorded")
	}
}
