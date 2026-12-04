package app

// A36 part 1: the impact report reads the code, runs the real checks, and changes
// nothing. A batch decision is recorded for the whole list at once, and a bad id or a
// missing tree is refused plainly.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// auditTree makes a temp Go module with one hardcoded key, and returns its dir.
func auditTree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module audittest\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `package audittest

var apiKey = "sk-test1234567890abcdef"

func Key() string { return apiKey }
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSelfAuditReportsChecksAndImpact(t *testing.T) {
	g := testGW(t)
	dir := auditTree(t)
	before := auditHashOf(dir)

	rep := g.auditRun("project:test", dir, "test")
	if len(rep.Checks) == 0 {
		t.Fatal("a real Go tree must produce real check results")
	}
	for _, c := range rep.Checks {
		if c.Name == "go" || c.Name == "go.mod" {
			t.Fatalf("a real Go tree must run real checks, got availability note: %+v", c)
		}
		if !c.OK {
			t.Fatalf("check %s failed on a clean tree: %s", c.Name, c.Out)
		}
	}
	var secret *auditFinding
	for i := range rep.Findings {
		if rep.Findings[i].Rule == "hardcoded_secret" {
			secret = &rep.Findings[i]
		}
	}
	if secret == nil {
		t.Fatalf("the hardcoded key must be found: %+v", rep.Findings)
	}
	if len(secret.Impact.Checks) == 0 || secret.Impact.Area == "" || len(secret.Impact.Files) == 0 {
		t.Fatalf("every finding must say what a change touches and which checks prove it: %+v", secret.Impact)
	}
	if rep.Counts["files"] == 0 {
		t.Fatalf("the report must count the files it read: %+v", rep.Counts)
	}
	if after := auditHashOf(dir); after != before {
		t.Fatal("the audit must never change the code it reads")
	}

	g.auditSave(rep)
	loaded := g.auditLoad()
	if loaded.At == "" || len(loaded.Findings) != len(rep.Findings) {
		t.Fatalf("the saved report must come back as it was: %+v", loaded)
	}
}

func TestSelfAuditSaysWhenThereIsNothingToCheck(t *testing.T) {
	g := testGW(t)
	dir := t.TempDir() // no go.mod: nothing real to run
	if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := g.auditRun("project:empty", dir, "test")
	if len(rep.Checks) != 1 || rep.Checks[0].Note == "" {
		t.Fatalf("with no go.mod the report must say so instead of faking a result: %+v", rep.Checks)
	}
	if _, _, _, ok := g.auditTarget("missing-project-xyz"); ok {
		t.Fatal("a project that does not exist must be refused, not audited")
	}
}

func auditMux(g *Gateway) *http.ServeMux {
	mux := http.NewServeMux()
	g.registerSelfAudit(mux)
	return mux
}

func TestSelfAuditBatchDecision(t *testing.T) {
	g := testGW(t)
	dir := auditTree(t)
	rep := g.auditRun("project:test", dir, "test")
	if len(rep.Findings) == 0 {
		t.Fatal("need at least one finding to decide on")
	}
	ids := []string{}
	for _, f := range rep.Findings {
		ids = append(ids, f.ID)
	}
	g.auditSave(rep)

	mux := auditMux(g)
	body, _ := json.Marshal(map[string]any{"action": "approve", "ids": ids})
	r := httptest.NewRequest(http.MethodPost, "/api/selfaudit/decide", bytes.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("a valid batch decision must be accepted: %d %s", w.Code, w.Body.String())
	}
	st := g.loadSelfReview()
	for _, id := range ids {
		if st.Decisions[id].Status != "approved" {
			t.Fatalf("every id in the batch must be recorded: %+v", st.Decisions)
		}
	}

	// a bad id refuses the whole batch and records nothing
	bad, _ := json.Marshal(map[string]any{"action": "reject", "ids": []string{"not-an-id", ids[0]}})
	r = httptest.NewRequest(http.MethodPost, "/api/selfaudit/decide", bytes.NewReader(bad))
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatalf("a bad id must refuse the batch: %d", w.Code)
	}
	if st2 := g.loadSelfReview(); st2.Decisions[ids[0]].Status != "approved" {
		t.Fatal("a refused batch must not change earlier decisions")
	}

	// a missing action is refused
	bad2, _ := json.Marshal(map[string]any{"action": "maybe", "ids": ids})
	r = httptest.NewRequest(http.MethodPost, "/api/selfaudit/decide", bytes.NewReader(bad2))
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatalf("an unknown action must be refused: %d", w.Code)
	}
}

func TestSelfAuditEndpoints(t *testing.T) {
	g := testGW(t)
	mux := auditMux(g)

	// before any run, the report says so
	r := httptest.NewRequest(http.MethodGet, "/api/selfaudit", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	// empty home: a shaped empty report (at:"" marks "no run yet") plus the note, never a null
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"at":""`) || !strings.Contains(w.Body.String(), `"note":"لسه ماحصلش فحص`) || strings.Contains(w.Body.String(), `"report":null`) {
		t.Fatalf("before the first run the endpoint must say there is no report, without nulls: %d %s", w.Code, w.Body.String())
	}

	// a run on a missing project is a clear 404, not a fake report
	r = httptest.NewRequest(http.MethodPost, "/api/selfaudit/run?project=missing-xyz", nil)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 404 {
		t.Fatalf("a missing project must be a 404: %d %s", w.Code, w.Body.String())
	}

	// a run on a real project tree stores a report the GET returns
	dir := auditTree(t)
	proj := filepath.Join(g.P.Root, "projects", "auditproj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"go.mod", "main.go"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(proj, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r = httptest.NewRequest(http.MethodPost, "/api/selfaudit/run?project=auditproj", nil)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("a run on a real project must succeed: %d %s", w.Code, w.Body.String())
	}
	r = httptest.NewRequest(http.MethodGet, "/api/selfaudit", nil)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), `"target":"project:auditproj"`) {
		t.Fatalf("the stored report must name its target: %s", w.Body.String())
	}

	// a GET on the decision endpoint is refused
	r = httptest.NewRequest(http.MethodGet, "/api/selfaudit/decide", nil)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 405 {
		t.Fatalf("decide is POST only: %d", w.Code)
	}
}
