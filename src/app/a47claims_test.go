package app

// 47: the source check labels every sentence of an answer by where its evidence is: a
// link inside it, a file of the project it names, or nothing at all. The last one is the
// honest case the item asked for: a sentence that came from the model's own memory is
// counted and said out loud, never passed off as sourced.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSourceCheckLabelsEveryClaimByWhereItsEvidenceIs(t *testing.T) {
	g := testGW(t)
	root := filepath.Join(g.P.Root, "projects", "demo")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<html><head><title>صفحة الشرح</title></head><body>x</body></html>"))
	}))
	defer up.Close()

	text := "اللينك ده فيه الشرح " + up.URL + "/ok. وعدلت ملف main.go في المشروع. والقمر بيبعد عن الأرض ٣٨٤ ألف كيلومتر."
	w := call(g, "/api/sources/check", map[string]any{"text": text, "project": "demo"})
	if w.Code != 200 {
		t.Fatalf("source check failed: %d %s", w.Code, w.Body.String())
	}
	var out struct {
		Claims []srcClaim     `json:"claims"`
		Counts map[string]int `json:"counts"`
		Note   string         `json:"note"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("bad response: %v", err)
	}
	if len(out.Claims) != 3 {
		t.Fatalf("want 3 claims, got %d: %+v", len(out.Claims), out.Claims)
	}
	got := map[string]int{}
	for _, c := range out.Claims {
		got[c.Evidence]++
	}
	if got["link"] != 1 || got["project"] != 1 || got["model"] != 1 {
		t.Fatalf("want one claim of each kind, got %v: %+v", got, out.Claims)
	}
	if out.Counts["model"] != 1 || out.Counts["link"] != 1 {
		t.Fatalf("the counts must match the claims: %v", out.Counts)
	}
	for _, c := range out.Claims {
		if c.Evidence == "model" && !strings.Contains(c.Text, "القمر") {
			t.Errorf("the sentence with no source is the one about the moon, got %q", c.Text)
		}
		if c.Evidence == "project" && !strings.Contains(c.Text, "main.go") {
			t.Errorf("the project claim must be the one that names main.go, got %q", c.Text)
		}
	}
	if !strings.Contains(out.Note, "دماغ الموديل") {
		t.Errorf("the note must say plainly what a claim without a source is: %s", out.Note)
	}
}

func TestSourceCheckDoesNotCutAFileNameInHalf(t *testing.T) {
	g := testGW(t)
	root := filepath.Join(g.P.Root, "projects", "demo")
	if err := os.MkdirAll(filepath.Join(root, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "app", "router.go"), []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := call(g, "/api/sources/check", map[string]any{"text": "شفت app/router.go وفيه المشكلة.", "project": "demo"})
	if w.Code != 200 {
		t.Fatalf("source check failed: %d %s", w.Code, w.Body.String())
	}
	var out struct {
		Claims []srcClaim `json:"claims"`
	}
	json.Unmarshal(w.Body.Bytes(), &out)
	if len(out.Claims) != 1 {
		t.Fatalf("a dot inside a file name must not split the sentence: %+v", out.Claims)
	}
	if out.Claims[0].Evidence != "project" {
		t.Fatalf("app/router.go exists in the project, the claim is project-evidenced: %+v", out.Claims[0])
	}
}
