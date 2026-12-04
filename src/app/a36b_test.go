package app

// A36 part 2: the approved diff is applied exactly, and rolled back when a green check
// turns red. The program edits source only, never regenerates a fix, and keeps backups.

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

const applyOld = `var apiKey = "sk-test1234567890abcdef"`

// applyProject puts a Go module with one finding in a project and returns the gateway,
// the source file and the finding id.
func applyProject(t *testing.T) (*Gateway, string, string, *http.ServeMux) {
	t.Helper()
	g := testGW(t)
	src := auditTree(t)
	proj := filepath.Join(g.P.Root, "projects", "ap")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"go.mod", "main.go"} {
		b, _ := os.ReadFile(filepath.Join(src, n))
		os.WriteFile(filepath.Join(proj, n), b, 0o644)
	}
	rep := g.auditRun("project:ap", proj, "test")
	g.auditSave(rep)
	id := ""
	for _, f := range rep.Findings {
		if f.Rule == "hardcoded_secret" {
			id = f.ID
		}
	}
	if id == "" {
		t.Fatalf("need the secret finding: %+v", rep.Findings)
	}
	mux := http.NewServeMux()
	g.registerSelfAudit(mux)
	g.registerSelfApply(mux)
	return g, filepath.Join(proj, "main.go"), id, mux
}

func auditPost(mux *http.ServeMux, path string, v any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(v)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b)))
	return w
}

func storePatch(t *testing.T, mux *http.ServeMux, id string, newLine string) {
	t.Helper()
	w := auditPost(mux, "/api/selfaudit/patch", map[string]any{"id": id, "line": 3, "old": []string{applyOld}, "new": []string{newLine}})
	var out struct{ Diff string }
	json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != 200 || !strings.Contains(out.Diff, "\n+"+newLine+"\n") || !strings.Contains(out.Diff, "\n-"+applyOld+"\n") {
		t.Fatalf("the exact diff must be stored and shown back: %d %s", w.Code, w.Body.String())
	}
}

func approve(t *testing.T, mux *http.ServeMux, id string) {
	t.Helper()
	if w := auditPost(mux, "/api/selfaudit/decide", map[string]any{"action": "approve", "ids": []string{id}}); w.Code != 200 {
		t.Fatalf("approve: %d %s", w.Code, w.Body.String())
	}
}

func TestApplyExactApprovedDiffAndKeepBackup(t *testing.T) {
	g, file, id, mux := applyProject(t)
	storePatch(t, mux, id, `var apiKey = ""`)
	approve(t, mux, id)
	lg := g.auditApply(g.auditLoad())
	if lg.RolledBack || len(lg.Items) != 1 || lg.Items[0].Result != "applied" {
		t.Fatalf("the approved diff must apply: %+v", lg)
	}
	b, _ := os.ReadFile(file)
	if !strings.Contains(string(b), `var apiKey = ""`) || strings.Contains(string(b), "sk-test") {
		t.Fatalf("the file must hold exactly the approved change: %s", b)
	}
	if len(lg.Before) == 0 || len(lg.After) == 0 {
		t.Fatalf("checks must run before and after: %+v", lg)
	}
	bk, err := os.ReadFile(filepath.Join(lg.Backup, "main.go"))
	if err != nil || !strings.Contains(string(bk), "sk-test") {
		t.Fatalf("the original must be kept in a backup: %v", err)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/selfaudit/applied", nil))
	if !strings.Contains(w.Body.String(), `"applied"`) {
		t.Fatalf("the result must be logged with its time: %s", w.Body.String())
	}
}

func TestApplyRollsBackWhenAGreenCheckTurnsRed(t *testing.T) {
	g, file, id, mux := applyProject(t)
	before, _ := os.ReadFile(file)
	storePatch(t, mux, id, `var apiKey = = broken`)
	approve(t, mux, id)
	lg := g.auditApply(g.auditLoad())
	if !lg.RolledBack || lg.Items[0].Result != "rolled_back" || !strings.Contains(lg.Why, "go build") {
		t.Fatalf("a change that breaks the build must be rolled back and say which check: %+v", lg)
	}
	after, _ := os.ReadFile(file)
	if !bytes.Equal(before, after) {
		t.Fatal("rollback must restore the file byte for byte")
	}
}

func TestApplyRefusesWhatWasNotApprovedOrChanged(t *testing.T) {
	g, file, id, mux := applyProject(t)
	before, _ := os.ReadFile(file)

	// a stored diff with no approval is never applied
	storePatch(t, mux, id, `var apiKey = ""`)
	if lg := g.auditApply(g.auditLoad()); len(lg.Items) != 0 {
		t.Fatalf("an unapproved diff must not be touched: %+v", lg)
	}

	// approved, then the stored diff is swapped: the hash no longer matches
	approve(t, mux, id)
	st := g.applyLoad()
	p := st.Patches[id]
	p.New = []string{`var apiKey = "other"`}
	st.Patches[id] = p
	writeJSON(g.applyPath(), st)
	lg := g.auditApply(g.auditLoad())
	if len(lg.Items) != 1 || lg.Items[0].Result != "skipped" || !strings.Contains(lg.Items[0].Why, "اتغير بعد الموافقة") {
		t.Fatalf("a diff that changed after approval must be refused: %+v", lg)
	}

	// storing a new diff through the API clears the approval
	storePatch(t, mux, id, `var apiKey = "x"`)
	if g.applyLoad().Approved[id] != "" {
		t.Fatal("a new diff needs a new approval")
	}

	// approved again, but the file changed since the diff was shown
	approve(t, mux, id)
	os.WriteFile(file, bytes.Replace(before, []byte("sk-test1234567890abcdef"), []byte("sk-someone-else-edited"), 1), 0o644)
	edited, _ := os.ReadFile(file)
	lg = g.auditApply(g.auditLoad())
	if len(lg.Items) != 1 || lg.Items[0].Result != "skipped" {
		t.Fatalf("a file that changed since the diff was shown must be skipped: %+v", lg)
	}
	if now, _ := os.ReadFile(file); !bytes.Equal(now, edited) {
		t.Fatal("a skipped item must leave the file alone")
	}

	// a diff for a path outside the report, or a bad id, is refused at storing time
	if w := auditPost(mux, "/api/selfaudit/patch", map[string]any{"id": "nothex", "line": 1, "old": []string{"a"}, "new": []string{"b"}}); w.Code != 400 {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := auditPost(mux, "/api/selfaudit/patch", map[string]any{"id": id, "line": 3, "old": []string{"not what is there"}, "new": []string{"b"}}); w.Code != 409 {
		t.Fatalf("lines that are not in the file must be refused: %d", w.Code)
	}
}

func TestApplyNeedsARealCheckToCompareAgainst(t *testing.T) {
	g := testGW(t)
	proj := filepath.Join(g.P.Root, "projects", "nomod")
	os.MkdirAll(proj, 0o755)
	os.WriteFile(filepath.Join(proj, "x.go"), []byte("package x\n\nvar apiKey = \"sk-test1234567890abcdef\"\n"), 0o644)
	rep := g.auditRun("project:nomod", proj, "test")
	g.auditSave(rep)
	id := ""
	for _, f := range rep.Findings {
		if f.Rule == "hardcoded_secret" {
			id = f.ID
		}
	}
	mux := http.NewServeMux()
	g.registerSelfAudit(mux)
	g.registerSelfApply(mux)
	auditPost(mux, "/api/selfaudit/patch", map[string]any{"id": id, "line": 3, "old": []string{`var apiKey = "sk-test1234567890abcdef"`}, "new": []string{`var apiKey = ""`}})
	approve(t, mux, id)
	lg := g.auditApply(g.auditLoad())
	b, _ := os.ReadFile(filepath.Join(proj, "x.go"))
	if !strings.Contains(string(b), "sk-test") || !strings.Contains(lg.Why, "مطبقتش") {
		t.Fatalf("with no real check nothing may be applied: %+v %s", lg, b)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/selfaudit/apply", nil))
	if w.Code != 405 {
		t.Fatalf("apply is POST only: %d", w.Code)
	}
}
