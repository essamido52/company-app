package app

// UI audit: every page and every element, driven exactly the way the dashboard JS
// drives it (same endpoints, same methods, same fields). Each subtest is one
// checklist line; a failure here is a broken element in the UI.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type auditClient struct {
	t   *testing.T
	srv *httptest.Server
}

func (a *auditClient) call(method, path string, body any) (int, map[string]any) {
	a.t.Helper()
	var rd *strings.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = strings.NewReader(string(b))
	} else {
		rd = strings.NewReader("")
	}
	req, _ := http.NewRequest(method, a.srv.URL+path, rd)
	resp, err := a.srv.Client().Do(req)
	if err != nil {
		a.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	var m map[string]any
	var arr []any
	dec := json.NewDecoder(resp.Body)
	if err := dec.Decode(&m); err != nil {
		resp2, _ := http.NewRequest(method, a.srv.URL+path, strings.NewReader(""))
		_ = resp2
		_ = arr
		return resp.StatusCode, map[string]any{"_unparsed": true}
	}
	if e, ok := m["error"].(map[string]any); ok {
		a.t.Fatalf("%s %s: error %v", method, path, e["message"])
	}
	return resp.StatusCode, m
}

func (a *auditClient) getArr(path string) []any {
	a.t.Helper()
	resp, err := a.srv.Client().Get(a.srv.URL + path)
	if err != nil {
		a.t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	var arr []any
	if err := json.NewDecoder(resp.Body).Decode(&arr); err != nil {
		a.t.Fatalf("GET %s: not an array: %v", path, err)
	}
	return arr
}

func mustFields(t *testing.T, m map[string]any, what string, fields ...string) {
	t.Helper()
	for _, f := range fields {
		if _, ok := m[f]; !ok {
			t.Errorf("%s: missing field %q the JS reads", what, f)
		}
	}
}

// auditGateway boots the real app with a stubbed company brain and a fake
// OpenAI-compatible upstream with two models, and adds the account through the real
// add-account endpoint (the same one the "إضافة وفحص" button calls).
func auditGateway(t *testing.T) (*Gateway, *auditClient) {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/models"):
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "fake-strong"}, {"id": "fake-light"}}})
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": "تمام"}}}})
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(up.Close)

	g := testGW(t)
	m := openTestStore(t, g.P.Root)
	g.Mem = m
	e := g.engine()
	e.Retry = 20 * time.Millisecond
	e.llm = func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		e.realLLM = false
		sys := msgs[0].Content
		switch {
		case strings.Contains(sys, "فريق استقبال"):
			return "فهمت. المقاسات؟", "m1", nil
		case strings.Contains(sys, "مواصفات مكتوبة"):
			return "# مواصفات\nدالة Add تجمع رقمين.", "m1", nil
		case strings.Contains(sys, "خطة تنفيذ"):
			return "# المرحلة 1\n## خطوة 1\n1. دالة Add في calc.go مع اختبار: Add(2,3)=5\n", "m1", nil
		case strings.Contains(sys, "مراجع مستقل"):
			return "VERDICT: PASS", "m2", nil
		default:
			return goodCode, "m1", nil
		}
	}
	srv := httptest.NewServer(g.Handler())
	t.Cleanup(srv.Close)
	ac := &auditClient{t: t, srv: srv}

	// the add-account button
	code, res := ac.call("POST", "/api/account/add", map[string]any{
		"provider": "custom", "label": "fake", "key": "x", "extra": map[string]string{"base_url": up.URL + "/v1"},
	})
	if code != 200 {
		t.Fatalf("account add: %d %v", code, res)
	}
	mustFields(t, res, "account add", "message")
	return g, ac
}

func TestAuditDashboardPage(t *testing.T) {
	g, ac := auditGateway(t)

	_, st := ac.call("GET", "/api/status", nil)
	mustFields(t, st, "status", "providers", "accounts", "active", "working_strong", "need_router_key")
	provs, _ := st["providers"].([]any)
	if len(provs) == 0 {
		t.Fatal("status: no providers")
	}
	p0 := provs[0].(map[string]any)
	mustFields(t, p0, "provider row", "id", "name", "ModelCount", "StrongCount", "note", "limit_scope", "rotate_accounts")
	// the provider with the added account must show its models, not zero
	found := false
	for _, pv := range provs {
		p := pv.(map[string]any)
		if p["id"] == "custom" {
			found = true
			if p["ModelCount"].(float64) == 0 {
				t.Error("custom provider shows 0 models after a working key was added")
			}
		}
	}
	if !found {
		t.Error("custom provider missing from status")
	}
	accs, _ := st["accounts"].([]any)
	if len(accs) != 1 {
		t.Fatalf("accounts %v", accs)
	}
	a0 := accs[0].(map[string]any)
	mustFields(t, a0, "account row", "ID", "Label", "Provider", "Enabled", "Invalid", "Requests", "Failures", "KeyMask")

	env := ac.getArr("/api/env")
	if len(env) == 0 {
		t.Error("env card empty")
	} else {
		mustFields(t, env[0].(map[string]any), "env row", "name", "found")
	}

	_, ss := ac.call("GET", "/api/store/stats", nil)
	mustFields(t, ss, "store stats", "plain_bytes", "packed_bytes", "saved_bytes", "files", "packed_files")

	_, tl := ac.call("GET", "/api/tools", nil)
	if _, ok := tl["servers"]; !ok {
		t.Error("tools: no servers field")
	}

	_, ops := ac.call("GET", "/api/ops", nil)
	opsArr, _ := ops["ops"].([]any)
	if len(opsArr) == 0 {
		t.Fatal("ops card empty")
	}
	for _, ov := range opsArr {
		o := ov.(map[string]any)
		mustFields(t, o, "ops row", "id", "title", "state")
	}

	_, ver := ac.call("GET", "/api/version", nil)
	mustFields(t, ver, "version", "version")

	_, uc := ac.call("GET", "/api/update/check", nil)
	mustFields(t, uc, "update check", "info", "auto", "apply")
	info := uc["info"].(map[string]any)
	mustFields(t, info, "update info", "current", "checked_at")

	// settings page: the update log endpoint must answer with both logs
	_, lg := ac.call("GET", "/api/update/log", nil)
	mustFields(t, lg, "update log", "update", "restart")

	_ = g
}

func TestAuditProbeButtonFullCycle(t *testing.T) {
	_, ac := auditGateway(t)
	// exactly what the "افحص الموديلات" button does
	_, r := ac.call("POST", "/api/models/probe", nil)
	mustFields(t, r, "probe", "running", "total", "done", "ok", "failed", "failures", "working")
	deadline := time.Now().Add(60 * time.Second)
	for {
		_, r = ac.call("GET", "/api/models/probe", nil)
		if !r["running"].(bool) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("probe never finished")
		}
		time.Sleep(200 * time.Millisecond)
	}
	if r["total"].(float64) == 0 {
		t.Fatal("probe ran on zero models though a working account with models exists")
	}
	if r["done"].(float64) != r["total"].(float64) {
		t.Fatalf("probe done %v != total %v", r["done"], r["total"])
	}
	working, _ := r["working"].([]any)
	if len(working) == 0 {
		t.Fatal("probe found nothing working against a healthy upstream")
	}
}

func TestAuditProvidersPageButtons(t *testing.T) {
	_, ac := auditGateway(t)
	// free-model refresh button
	_, rr := ac.call("POST", "/api/models/refresh", nil)
	if len(rr) == 0 {
		t.Error("refresh returned nothing to show")
	}
	// cooldown clear button
	ac.call("POST", "/api/cooldown/clear", nil)
	// rotate toggle button
	ac.call("POST", "/api/provider/rotate?id=custom", nil)
	ac.call("POST", "/api/provider/rotate?id=custom", nil) // back
	// account toggle button
	_, st := ac.call("GET", "/api/status", nil)
	id := st["accounts"].([]any)[0].(map[string]any)["ID"].(string)
	ac.call("POST", "/api/account/toggle?id="+id, nil)
	_, st2 := ac.call("GET", "/api/status", nil)
	if st2["accounts"].([]any)[0].(map[string]any)["Enabled"].(bool) {
		t.Error("toggle did not disable the account")
	}
	ac.call("POST", "/api/account/toggle?id="+id, nil)
	// bench buttons: start shows running, stop ends it (full bench covered by bench_test)
	_, br := ac.call("POST", "/api/bench", nil)
	mustFields(t, br, "bench", "running", "rows")
	ac.call("DELETE", "/api/bench", nil)
}

func TestAuditProjectFlowPages(t *testing.T) {
	g, ac := auditGateway(t)
	e := g.engine()

	// chat page: create project, send message, spec, plan
	ac.call("POST", "/api/projects/create", map[string]string{"Name": "audit"})
	projs := ac.getArr("/api/projects")
	seen := false
	for _, pv := range projs {
		p := pv.(map[string]any)
		mustFields(t, p, "project row", "name", "accepted", "total", "status", "spec", "approved")
		if p["name"] == "audit" {
			seen = true
		}
		if strings.HasPrefix(p["name"].(string), "selftest-") {
			t.Error("selftest project visible in selectors")
		}
	}
	if !seen {
		t.Fatal("created project not listed")
	}

	_, reply := ac.call("POST", "/api/chat/send", map[string]string{"Project": "audit", "Text": "عايز آلة حاسبة"})
	mustFields(t, reply, "chat send", "reply", "model")
	hist := ac.getArr("/api/chat/history?project=audit")
	if len(hist) < 2 {
		t.Fatalf("chat history %v", hist)
	}
	mustFields(t, hist[0].(map[string]any), "chat msg", "who", "text", "ts")

	ac.call("POST", "/api/spec/generate", map[string]string{"Project": "audit"})
	_, sg := ac.call("GET", "/api/spec/get?project=audit", nil)
	mustFields(t, sg, "spec get", "exists", "spec", "approved")
	if !sg["exists"].(bool) {
		t.Fatal("spec not generated")
	}
	ac.call("POST", "/api/spec/approve", map[string]string{"Project": "audit"})
	_, pg := ac.call("POST", "/api/plan/generate", map[string]string{"Project": "audit"})
	mustFields(t, pg, "plan generate", "added")

	// live run page: start, state, events, files, file, pause/resume/stop
	ac.call("POST", "/api/run/start", map[string]string{"Project": "audit"})
	waitStatus(t, e, "audit", "done", "blocked")
	_, rs := ac.call("GET", "/api/run/state?project=audit", nil)
	mustFields(t, rs, "run state", "state", "accepted", "total")
	st0 := rs["state"].(map[string]any)
	mustFields(t, st0, "run state.state", "status", "text", "model", "attempt")
	evs := ac.getArr("/api/run/events?project=audit&after=0")
	if len(evs) == 0 {
		t.Fatal("no run events")
	}
	mustFields(t, evs[0].(map[string]any), "event", "id", "kind", "ts", "role", "text")
	files := ac.getArr("/api/run/files?project=audit")
	if len(files) == 0 {
		t.Fatal("run wrote no files")
	}
	resp, err := ac.srv.Client().Get(ac.srv.URL + "/api/run/file?project=audit&path=" + files[0].(string))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("run/file: %v %v", resp.StatusCode, err)
	}
	resp.Body.Close()
	resp, err = ac.srv.Client().Get(ac.srv.URL + "/preview/audit/")
	if err != nil || resp.StatusCode >= 500 {
		t.Fatalf("preview: %v %v", resp.StatusCode, err)
	}
	resp.Body.Close()
	ac.call("POST", "/api/run/pause", map[string]string{"Project": "audit"})
	ac.call("POST", "/api/run/resume", map[string]string{"Project": "audit"})
	ac.call("POST", "/api/run/stop", map[string]string{"Project": "audit"})
	ac.call("POST", "/api/run/stopall", nil)

	// edit box
	ac.call("POST", "/api/edit", map[string]string{"Project": "audit", "Text": "ضيف زرار", "Target": ""})

	// gates page
	_, gt := ac.call("GET", "/api/gates?project=audit", nil)
	gates, _ := gt["gates"].([]any)
	if len(gates) == 0 {
		t.Fatal("gates page: no gate results")
	}
	g0 := gates[0].(map[string]any)
	mustFields(t, g0, "gate row", "name", "applicable", "passed")

	// plan page ledger
	led := ac.getArr("/api/ledger?project=audit")
	if len(led) == 0 {
		t.Fatal("ledger empty after a finished run")
	}

	// errors and lessons page
	ac.getArr("/api/errors?project=audit")
	ac.getArr("/api/lessons")

	// rules page
	_, rc := ac.call("GET", "/api/rules/get", nil)
	mustFields(t, rc, "rules get", "text")
	ac.call("POST", "/api/rules/set", map[string]string{"Scope": "core", "Project": "", "Text": "قاعدة تجريبية"})
	_, rc2 := ac.call("GET", "/api/rules/get", nil)
	if rc2["text"] != "قاعدة تجريبية" {
		t.Error("rules set did not stick")
	}
	ac.call("GET", "/api/rules/get?scope=project&project=audit", nil)

	// results page
	ac.call("GET", "/api/store/list", nil)
	_, pk := ac.call("POST", "/api/store/pack", nil)
	mustFields(t, pk, "store pack", "packed_files")
	_, ex := ac.call("POST", "/api/store/export", nil)
	mustFields(t, ex, "store export", "exported")
}

func TestAuditMCPAndScoutDiscovery(t *testing.T) {
	g, ac := auditGateway(t)

	// local stdio MCP discovery: a config like Claude Desktop's, pointing at the helper
	cfgB, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"audit-stdio": map[string]any{
		"command": os.Args[0], "args": []string{"-test.run=TestMCPHelperProcess"}, "env": map[string]string{"GO_MCP_HELPER": "1"}}}})
	cfg := string(cfgB) // marshalled: a Windows path has backslashes that raw text would break
	os.MkdirAll(g.P.Config(), 0o755)
	if err := os.WriteFile(filepath.Join(g.P.Config(), "mcp.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	// the consent is bound to the command the config declares
	g.mcpRecordConsent("audit-stdio", os.Args[0], []string{"-test.run=TestMCPHelperProcess"}, true)
	g.mcpRefresh()
	_, tl := ac.call("GET", "/api/tools", nil)
	servers, _ := tl["servers"].([]any)
	foundLocal := false
	for _, sv := range servers {
		s := sv.(map[string]any)
		if s["name"] == "audit-stdio" {
			foundLocal = true
			if s["error"] != nil && s["error"] != "" {
				t.Errorf("local MCP server shows error: %v", s["error"])
			}
			tools, _ := s["tools"].([]any)
			if len(tools) == 0 {
				t.Error("local MCP server listed with no tools")
			}
			if _, hasEnv := s["env"]; hasEnv {
				t.Error("env leaked into /api/tools")
			}
		}
	}
	if !foundLocal {
		t.Fatal("local MCP server from config/mcp.json not discovered")
	}

	// scout remote add-ons: point the vetted list at a fake and run one pass
	srv := fakeToolMCP(t, false, "جواب")
	defer srv.Close()
	oldClient, oldList := scoutHTTPClient, vettedRemoteMCP
	scoutHTTPClient = srv.Client()
	vettedRemoteMCP = []remoteMCPDef{{Name: "AuditRemote", URL: srv.URL, Desc: "تجربة"}}
	defer func() { scoutHTTPClient, vettedRemoteMCP = oldClient, oldList }()
	g.scoutPass()
	_, tl2 := ac.call("GET", "/api/tools", nil)
	servers, _ = tl2["servers"].([]any)
	foundRemote := false
	for _, sv := range servers {
		s := sv.(map[string]any)
		if s["name"] == "AuditRemote" {
			foundRemote = true
			if s["error"] != nil && s["error"] != "" {
				t.Errorf("remote MCP shows error: %v", s["error"])
			}
		}
	}
	if !foundRemote {
		t.Fatal("vetted remote add-on not listed after scout pass")
	}
	// the ops card must report the scout
	_, ops := ac.call("GET", "/api/ops", nil)
	for _, ov := range ops["ops"].([]any) {
		o := ov.(map[string]any)
		if o["id"] == "scout" && o["state"] == "idle" {
			t.Error("scout op still idle after a pass")
		}
	}
}

func TestBusyForUpdateOnlyRunningBlocks(t *testing.T) {
	g := testGW(t)
	m := openTestStore(t, g.P.Root)
	g.Mem = m
	e := g.engine()
	for _, status := range []string{"waiting", "paused", "blocked", "done", "stopped"} {
		e.mu.Lock()
		e.runs["p"] = &Run{st: RunState{Project: "p", Status: status}}
		e.mu.Unlock()
		if e.BusyForUpdate() {
			t.Errorf("status %q must not block updates", status)
		}
	}
	e.mu.Lock()
	e.runs["p"] = &Run{st: RunState{Project: "p", Status: "running"}}
	e.mu.Unlock()
	if !e.BusyForUpdate() {
		t.Error("an actively running build must hold the update")
	}
}

func TestUpdateCheckReportsLastApply(t *testing.T) {
	g := testGW(t)
	srv := httptest.NewServer(g.Handler())
	defer srv.Close()
	g.mu.Lock()
	g.lastApply, g.lastApplyAt = "اتثبت 9.9.9 وبيتعمل restart", time.Now()
	g.mu.Unlock()
	resp, err := srv.Client().Get(srv.URL + "/api/update/check")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var m map[string]any
	json.NewDecoder(resp.Body).Decode(&m)
	apply, ok := m["apply"].(map[string]any)
	if !ok || !strings.Contains(fmt.Sprint(apply["msg"]), "9.9.9") {
		t.Fatalf("apply info missing: %v", m)
	}
}

var _ = atomic.AddInt32 // keep the import if unused in future edits

// TestStatusExposesRealGatewayAndGateCount: the dashboard values must come from the server.
func TestStatusExposesRealGatewayAndGateCount(t *testing.T) {
	g, ac := auditGateway(t)
	_ = g
	_, st := ac.call("GET", "/api/status", nil)
	if st["gateway"] == "" {
		t.Fatal("status must expose the real gateway address")
	}
	if gc, ok := st["gate_count"].(float64); !ok || gc != float64(GateCount()) {
		t.Fatalf("status gate_count %v != registry %d", st["gate_count"], GateCount())
	}
}
