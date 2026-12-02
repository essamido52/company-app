package app

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestEnvActionRejectsUnknown locks the endpoint contract: only named fixes run.
func TestEnvActionRejectsUnknown(t *testing.T) {
	if _, err := EnvAction("rm-rf"); err == nil {
		t.Fatal("unknown action must fail")
	}
	// On this platform python-install/docker-start must answer a message or a clean error, never panic.
	for _, a := range []string{"python-install", "docker-start"} {
		msg, err := EnvAction(a)
		if err == nil && msg == "" {
			t.Fatalf("%s: empty message", a)
		}
	}
}

// TestEnvActionEndpoint covers the POST route and its cache invalidation.
func TestEnvActionEndpoint(t *testing.T) {
	g := testGW(t)
	g.mu.Lock()
	g.envCache = []EnvItem{{Name: "Python", Found: false}}
	g.mu.Unlock()
	srv := httptest.NewServer(g.Handler())
	defer srv.Close()
	resp, err := srv.Client().Post(srv.URL+"/api/env/action", "application/json", bytes.NewBufferString(`{"action":"python-install"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	g.mu.Lock()
	stale := g.envCache
	g.mu.Unlock()
	if stale != nil {
		t.Fatal("a fired action must invalidate the env cache so the next read re-probes")
	}
	body, _ := json.Marshal(map[string]string{"action": "bogus"})
	r2, err := srv.Client().Post(srv.URL+"/api/env/action", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Body.Close()
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	json.NewDecoder(r2.Body).Decode(&e)
	if r2.StatusCode == 200 || !strings.Contains(e.Error.Message, "مش معروف") {
		t.Fatalf("unknown action must return an Arabic error, got %d %+v", r2.StatusCode, e)
	}
}
