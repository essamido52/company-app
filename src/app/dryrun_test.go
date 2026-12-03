package app

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// dryGW builds a gateway whose builder answers with reply(), plus a project with an
// approved spec, one plan item, and two files on disk (one to change, one to keep).
func dryGW(t *testing.T, reply func(prompt string) string) (*Gateway, string) {
	t.Helper()
	g := testGW(t)
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 5, MinPass: 3,
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			return reply(msgs[len(msgs)-1].Content), "fake-model", nil
		}}
	spec := "# سبي\nمشروع تجريبي\n"
	dir := scProject(t, g, "dr", map[string]string{
		"SPEC.md":     spec,
		"src/old.js":  "const a = 1;\n",
		"src/same.js": "const s = 0;\n",
	})
	if err := os.WriteFile(filepath.Join(dir, ".spec-approved"), []byte(specHash([]byte(spec))), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("dr", "# مرحلة\n1. اعمل ملف جديد وعدّل القديم\n"); err != nil {
		t.Fatal(err)
	}
	return g, dir
}

// The preview must report exactly what would change and must write nothing at all:
// no file created, no file modified, no item accepted, no memory change.
func TestDryRunPreviewsWithoutWritingAnything(t *testing.T) {
	g, dir := dryGW(t, func(string) string {
		return "=== FILE: src/new.js ===\nconst b = 2;\n=== END ===\n" +
			"=== FILE: src/old.js ===\nconst a = 1;\nconst c = 3;\n=== END ===\n" +
			"=== FILE: src/same.js ===\nconst s = 0;\n=== END ===\n"
	})
	before, _ := os.ReadFile(filepath.Join(dir, "src", "old.js"))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res := g.engine().DryRun(ctx, "dr")
	if res.Error != "" {
		t.Fatalf("dry run failed: %s", res.Error)
	}
	if res.Item != 1 || res.Model != "fake-model" {
		t.Fatalf("wrong item/model: %+v", res)
	}
	if len(res.Files) != 3 || res.Writable != 3 || res.Rejected != 0 {
		t.Fatalf("wrong file list: %+v", res.Files)
	}
	byPath := map[string]DryRunFile{}
	for _, f := range res.Files {
		byPath[f.Path] = f
	}
	if f := byPath["src/new.js"]; f.Action != "جديد" || f.Bytes == 0 {
		t.Fatalf("a new file must be reported as جديد: %+v", f)
	}
	if f := byPath["src/old.js"]; f.Action != "متغيّر" || f.Added != 1 || f.Removed != 0 {
		t.Fatalf("a changed file must carry its line diff: %+v", f)
	}
	if f := byPath["src/same.js"]; f.Action != "زي ما هو" {
		t.Fatalf("an identical file must be reported as زي ما هو: %+v", f)
	}

	// nothing was written
	if _, err := os.Stat(filepath.Join(dir, "src", "new.js")); !os.IsNotExist(err) {
		t.Fatalf("the preview created a file (err=%v)", err)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "src", "old.js")); string(after) != string(before) {
		t.Fatalf("the preview modified a file: %q", after)
	}
	// and nothing was accepted
	items, err := g.Mem.NextItems("dr", 5)
	if err != nil || len(items) != 1 || items[0].Num != 1 {
		t.Fatalf("the preview must leave the plan untouched: %v %+v", err, items)
	}
	if acc, _, _ := g.Mem.Progress("dr"); acc != 0 {
		t.Fatalf("the preview must not accept anything, got %d accepted", acc)
	}
	if !strings.Contains(res.Note, "مفيش أي كتابة") {
		t.Fatalf("the note must say nothing is written: %q", res.Note)
	}
}

// A reply with no FILE blocks must fail with the format reason, not with an empty
// file list that reads like "nothing to do".
func TestDryRunRejectsAReplyWithoutFiles(t *testing.T) {
	g, dir := dryGW(t, func(string) string { return "أهلاً، هعمل المطلوب." })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res := g.engine().DryRun(ctx, "dr")
	if res.Error == "" || !strings.Contains(res.Error, "الشكل المطلوب") {
		t.Fatalf("want the format error, got %+v", res)
	}
	if len(res.Files) != 0 {
		t.Fatalf("no files should be reported: %+v", res.Files)
	}
	if _, err := os.Stat(filepath.Join(dir, "src", "new.js")); !os.IsNotExist(err) {
		t.Fatal("nothing may be written on a failed preview")
	}
}

// The preview needs a spec and a plan point; without them it says so in Arabic.
func TestDryRunWithoutPlanOrSpecExplains(t *testing.T) {
	g := testGW(t)
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond,
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			t.Fatal("the model must not be called without a spec and a plan")
			return "", "", nil
		}}
	scProject(t, g, "empty", map[string]string{})
	res := g.engine().DryRun(context.Background(), "empty")
	if !strings.Contains(res.Error, "مواصفات") {
		t.Fatalf("want the missing-spec reason, got %+v", res)
	}
	spec := "# س\n"
	dir := scProject(t, g, "noplan", map[string]string{"SPEC.md": spec})
	os.WriteFile(filepath.Join(dir, ".spec-approved"), []byte(specHash([]byte(spec))), 0o644)
	res = g.engine().DryRun(context.Background(), "noplan")
	if !strings.Contains(res.Error, "نقاط") {
		t.Fatalf("want the missing-plan reason, got %+v", res)
	}
}

// The endpoint is POST-only, checks the project name, and answers with the preview.
func TestRunDryEndpoint(t *testing.T) {
	g, _ := dryGW(t, func(string) string {
		return "=== FILE: src/new.js ===\nconst b = 2;\n=== END ===\n"
	})
	rec := httptest.NewRecorder()
	g.handleRunDry(rec, httptest.NewRequest("GET", "/api/run/dry", nil))
	if rec.Code != 405 {
		t.Fatalf("GET must be refused, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	g.handleRunDry(rec, httptest.NewRequest("POST", "/api/run/dry", strings.NewReader(`{"Project":"../evil"}`)))
	if rec.Code != 400 {
		t.Fatalf("a bad project name must be refused, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	g.handleRunDry(rec, httptest.NewRequest("POST", "/api/run/dry", strings.NewReader(`{"Project":"dr"}`)))
	if rec.Code != 200 {
		t.Fatalf("preview failed: %d %s", rec.Code, rec.Body.String())
	}
	var res DryRunResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("bad json: %v", err)
	}
	if res.Project != "dr" || len(res.Files) != 1 || res.Files[0].Action != "جديد" {
		t.Fatalf("wrong preview answer: %+v", res)
	}
}
