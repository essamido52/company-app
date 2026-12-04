package app

// Tests for the overnight extras (handoff21): each endpoint against a real
// httptest gateway and a fake provider, no canned shortcuts.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func extrasGW(t *testing.T) (*Gateway, *httptest.Server, string) {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/models"):
			if r.Header.Get("Authorization") != "Bearer good" {
				w.WriteHeader(401)
				json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"message": "bad key"}})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "llama-3.3-70b"}}})
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			json.NewEncoder(w).Encode(map[string]any{"model": "llama-3.3-70b", "choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": "pong"}}}})
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(up.Close)
	g := testGW(t)
	m := openTestStore(t, g.P.Root)
	g.Mem = m
	srv := httptest.NewServer(g.Handler())
	t.Cleanup(srv.Close)
	return g, srv, up.URL
}

func xpost(t *testing.T, srv *httptest.Server, path, body string) (int, map[string]any) {
	t.Helper()
	resp, err := srv.Client().Post(srv.URL+path, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer resp.Body.Close()
	var m map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&m)
	return resp.StatusCode, m
}

func xget(t *testing.T, srv *httptest.Server, path string) (int, map[string]any) {
	t.Helper()
	resp, err := srv.Client().Get(srv.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	var m map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&m)
	return resp.StatusCode, m
}

// the test-key endpoint validates against the real provider and saves nothing
func TestAccountCheckEndpoint(t *testing.T) {
	_, srv, up := extrasGW(t)
	code, r := xpost(t, srv, "/api/account/check", `{"Provider":"custom","Key":"good","Extra":{"base_url":"`+up+`/v1"}}`)
	if code != 200 || r["ok"] != true {
		t.Fatalf("check good key: %d %v", code, r)
	}
	code, r = xpost(t, srv, "/api/account/check", `{"Provider":"custom","Key":"bad","Extra":{"base_url":"`+up+`/v1"}}`)
	if code != 200 || r["ok"] != false || r["error"] == nil {
		t.Fatalf("check bad key: %d %v", code, r)
	}
	code, st := xget(t, srv, "/api/status")
	if code != 200 || len(st["accounts"].([]any)) != 0 {
		t.Fatalf("check must not save: %v", st["accounts"])
	}
}

// a rejected key is saved but flagged invalid, so it shows clearly in the UI
// A wrong key is refused when it is added, and nothing is saved: the owner hears about
// it there, not at the first use.
func TestAddBadKeyIsRefusedAtAdd(t *testing.T) {
	_, srv, up := extrasGW(t)
	code, r := xpost(t, srv, "/api/account/add", `{"Provider":"custom","Label":"bad","Key":"bad","Extra":{"base_url":"`+up+`/v1"}}`)
	if code != 400 {
		t.Fatalf("a rejected key must be refused at add time: %d %v", code, r)
	}
	if msg, _ := r["error"].(map[string]any)["message"].(string); !strings.Contains(msg, "اترفض") {
		t.Fatalf("the refusal must say the key was rejected: %v", r)
	}
	_, st := xget(t, srv, "/api/status")
	if accs := st["accounts"].([]any); len(accs) != 0 {
		t.Fatalf("a refused key must not be saved: %v", accs)
	}
	// a working key is accepted with the same single request, and its models are kept
	code, r = xpost(t, srv, "/api/account/add", `{"Provider":"custom","Label":"ok","Key":"good","Extra":{"base_url":"`+up+`/v1"}}`)
	if code != 200 {
		t.Fatalf("a working key must be accepted: %d %v", code, r)
	}
}

func TestCheckAllAccounts(t *testing.T) {
	_, srv, up := extrasGW(t)
	xpost(t, srv, "/api/account/add", `{"Provider":"custom","Label":"good1","Key":"good","Extra":{"base_url":"`+up+`/v1"}}`)
	if code, _ := xpost(t, srv, "/api/account/add", `{"Provider":"custom","Label":"bad1","Key":"bad","Extra":{"base_url":"`+up+`/v1"}}`); code != 400 {
		t.Fatalf("a rejected key must be refused at add time, got %d", code)
	}
	code, r := xpost(t, srv, "/api/accounts/check-all", "")
	if code != 200 || r["count"].(float64) != 1 {
		t.Fatalf("check-all: %d %v", code, r)
	}
	rows := r["rows"].([]any)
	good := false
	for _, x := range rows {
		row := x.(map[string]any)
		if row["label"] == "good1" && row["ok"] == true {
			good = true
		}
	}
	if !good {
		t.Fatalf("check-all rows: %v", rows)
	}
}

func TestRulesRoundtrip(t *testing.T) {
	_, srv, _ := extrasGW(t)

	code, exp := xget(t, srv, "/api/rules/export")
	if code != 200 {
		t.Fatalf("rules export: %d", code)
	}
	if exp["core"] == nil || exp["core"] == "" {
		t.Fatal("rules export: core empty")
	}
	path, _ := exp["path"].(string)
	if path == "" {
		t.Fatal("rules export: no file path")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("rules export file missing: %v", err)
	}

	if _, r := xpost(t, srv, "/api/rules/set", `{"Scope":"core","Text":"قاعدة مميزة ١٢٣"}`); r == nil {
		t.Fatal("rules set failed")
	}
	xget(t, srv, "/api/rules/export")
	os.WriteFile(filepath.Join(filepath.Dir(filepath.Dir(path)), "config", "rules", "core-rules.md"), []byte("ممسوحة"), 0o644)
	code, imp := xpost(t, srv, "/api/rules/import", "")
	if code != 200 {
		t.Fatalf("rules import: %d %v", code, imp)
	}
	code, got := xget(t, srv, "/api/rules/get")
	if code != 200 || !strings.Contains(got["text"].(string), "قاعدة مميزة ١٢٣") {
		t.Fatalf("rules roundtrip failed: %v", got)
	}
}

func TestUsageTodayRoutingCooldowns(t *testing.T) {
	_, srv, _ := extrasGW(t)
	code, u := xget(t, srv, "/api/usage/today")
	if code != 200 || u["date"] == nil {
		t.Fatalf("usage today: %d %v", code, u)
	}
	code, rt := xget(t, srv, "/api/routing/recent")
	if code != 200 {
		t.Fatalf("routing recent: %d %v", code, rt)
	}
	code, _ = xget(t, srv, "/api/cooldowns")
	if code != 200 {
		t.Fatalf("cooldowns: %d", code)
	}
}

func TestChatExportWritesMarkdown(t *testing.T) {
	_, srv, _ := extrasGW(t)
	if _, r := xpost(t, srv, "/api/projects/create", `{"Name":"expproj"}`); r == nil {
		t.Fatal("project create")
	}
	xpost(t, srv, "/api/chat/send", `{"Project":"expproj","Text":"اهلا"}`)
	code, r := xget(t, srv, "/api/chat/export?project=expproj")
	if code != 200 || r["path"] == nil {
		t.Fatalf("chat export: %d %v", code, r)
	}
	b, err := os.ReadFile(r["path"].(string))
	if err != nil || !strings.Contains(string(b), "اهلا") {
		t.Fatalf("chat export content: %v", err)
	}
}

// the chat error bubble: a failed send must leave a visible message in history
func TestChatErrorBubble(t *testing.T) {
	_, srv, _ := extrasGW(t)
	xpost(t, srv, "/api/projects/create", `{"Name":"bubbleproj"}`)
	xpost(t, srv, "/api/chat/send", `{"Project":"bubbleproj","Text":"test"}`)
	code, hist := xget(t, srv, "/api/chat/history?project=bubbleproj")
	if code != 200 {
		t.Fatalf("history: %d", code)
	}
	_ = hist
	// history returns an array; read it raw
	resp, _ := srv.Client().Get(srv.URL + "/api/chat/history?project=bubbleproj")
	var arr []map[string]string
	json.NewDecoder(resp.Body).Decode(&arr)
	resp.Body.Close()
	found := false
	for _, m := range arr {
		if m["who"] == "company" && strings.HasPrefix(m["text"], "⚠") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no error bubble in history: %v", arr)
	}
}

// Decisions log: key decisions land in data/decisions.jsonl with reasons and
// come back newest-first from /api/decisions.
func TestDecisionsLog(t *testing.T) {
	g, srv, _ := extrasGW(t)
	g.logDecision("spec", "اتوافق على مواصفات demo", "اختبار")
	g.logDecision("rules", "تحديث قواعد أساسية", "اختبار")
	code, out := xget(t, srv, "/api/decisions")
	if code != 200 {
		t.Fatalf("decisions: %d", code)
	}
	raw, _ := json.Marshal(out)
	var res struct {
		Items []decisionEntry `json:"items"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 2 || res.Items[0].Kind != "rules" || res.Items[1].Kind != "spec" {
		t.Fatalf("bad decisions order/content: %+v", res.Items)
	}
	if res.Items[0].Reason == "" || res.Items[0].Time == "" {
		t.Fatal("decision missing reason/time")
	}
}
