package app

// Stream 4, item 23: tests for the program reviewing code and proposing changes.
// The sample source is written to disk, scanned through the real endpoint, and
// the decisions are checked in the stored file.

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const s4Secret = "sk-live-abcdefghijklmnop1234"

func s4src(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	long := "package sample\n\nimport \"errors\"\n\n// TODO: تنظيف الدالة دي\n\nfunc longOne(n int) (int, error) {\n\ttotal := 0\n"
	for i := 0; i < 130; i++ {
		long += "\ttotal += n\n"
	}
	long += "\treturn total, nil\n}\n\nfunc fragile() error {\n\terr := errors.New(\"boom\")\n\tif err != nil {\n\t}\n\tpanic(\"not here\")\n}\n"
	long += "\nvar apiKey = \"" + s4Secret + "\"\n"
	if err := os.WriteFile(filepath.Join(dir, "sample.go"), []byte(long), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func s4raw(t *testing.T, srv *httptest.Server, path string) (int, string) {
	t.Helper()
	resp, err := srv.Client().Get(srv.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// The scan finds the real problems in the sample file, and never prints the secret.
func TestSelfReviewFindsRealProblems(t *testing.T) {
	dir := s4src(t)
	t.Setenv("COMPANYAPP_SRC", dir)
	g := testGW(t)
	srv := s4server(t, g)

	code, body := s4raw(t, srv, "/api/selfreview")
	if code != 200 {
		t.Fatalf("selfreview: %d %s", code, body)
	}
	var res selfReviewResponse
	if err := json.Unmarshal([]byte(body), &res); err != nil {
		t.Fatal(err)
	}
	if res.Target != "self" || res.Files != 1 {
		t.Fatalf("expected target=self with 1 file, got %q/%d", res.Target, res.Files)
	}
	if strings.Contains(body, s4Secret) {
		t.Fatalf("the response leaked the secret value")
	}
	got := map[string]bool{}
	for _, p := range res.Proposals {
		got[p.Rule] = true
		if p.ID == "" || p.Status != "pending" || p.Proposal == "" {
			t.Fatalf("proposal is missing fields: %+v", p)
		}
	}
	for _, want := range []string{"todo_marker", "long_function", "empty_error_block", "panic_in_code", "hardcoded_secret", "missing_test"} {
		if !got[want] {
			t.Fatalf("rule %q not found in %+v", want, got)
		}
	}
	if res.Counts["high"] == 0 || res.Counts["pending"] == 0 {
		t.Fatalf("counts are wrong: %+v", res.Counts)
	}
	// severity ordering: every high proposal comes before any low one
	rank := map[string]int{"high": 0, "medium": 1, "low": 2}
	for i := 1; i < len(res.Proposals); i++ {
		if rank[res.Proposals[i-1].Severity] > rank[res.Proposals[i].Severity] {
			t.Fatalf("proposals are not sorted by severity at %d: %+v", i, res.Proposals)
		}
	}
}

// Approving records the decision and says plainly that nothing was applied.
func TestSelfReviewDecisionIsRecordedNotApplied(t *testing.T) {
	dir := s4src(t)
	t.Setenv("COMPANYAPP_SRC", dir)
	g := testGW(t)
	srv := s4server(t, g)

	var res selfReviewResponse
	if code := s4get(t, srv, "/api/selfreview", &res); code != 200 || len(res.Proposals) == 0 {
		t.Fatalf("scan: %d %+v", code, res)
	}
	var target string
	for _, p := range res.Proposals {
		if p.Rule == "hardcoded_secret" {
			target = p.ID
			break
		}
	}
	if target == "" {
		t.Fatalf("no secret proposal to decide on: %+v", res.Proposals)
	}
	before, err := os.ReadFile(filepath.Join(dir, "sample.go"))
	if err != nil {
		t.Fatal(err)
	}

	var dec map[string]any
	if code := s4post(t, srv, "/api/selfreview/decide", `{"id":"`+target+`","action":"approve","note":"شيله من الكود"}`, &dec); code != 200 {
		t.Fatalf("decide: %d %v", code, dec)
	}
	if dec["status"] != "approved" || dec["applied"] != false {
		t.Fatalf("decision must be recorded and not applied: %v", dec)
	}

	after, err := os.ReadFile(filepath.Join(dir, "sample.go"))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("the program changed the source file, it must never do that")
	}

	var all selfReviewResponse
	if code := s4get(t, srv, "/api/selfreview?status=all", &all); code != 200 {
		t.Fatalf("scan all: %d", code)
	}
	found := false
	for _, p := range all.Proposals {
		if p.ID == target {
			found = true
			if p.Status != "approved" || p.Decided == "" {
				t.Fatalf("stored decision not merged back: %+v", p)
			}
		}
	}
	if !found {
		t.Fatalf("approved proposal disappeared from the list")
	}
	// the default view hides decided proposals
	var pending selfReviewResponse
	if code := s4get(t, srv, "/api/selfreview", &pending); code != 200 {
		t.Fatalf("scan pending: %d", code)
	}
	for _, p := range pending.Proposals {
		if p.ID == target {
			t.Fatalf("decided proposal still shown as pending")
		}
	}

	var hist struct {
		Items []map[string]any `json:"items"`
		Count int              `json:"count"`
	}
	if code := s4get(t, srv, "/api/selfreview/history", &hist); code != 200 || hist.Count != 1 || hist.Items[0]["id"] != target {
		t.Fatalf("history is wrong: %d %+v", code, hist)
	}
}

// A project can be reviewed too, and bad input is refused.
func TestSelfReviewProjectTargetAndInput(t *testing.T) {
	g, srv := s4gw(t)
	dir := filepath.Join(g.P.Root, "projects", "pyproj")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "job.py"), []byte("def run():\n    try:\n        work()\n    except Exception:\n        pass\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var res selfReviewResponse
	if code := s4get(t, srv, "/api/selfreview?project=pyproj", &res); code != 200 {
		t.Fatalf("project review: %d", code)
	}
	if res.Target != "project:pyproj" || res.Files != 1 {
		t.Fatalf("wrong target: %q files=%d", res.Target, res.Files)
	}
	found := false
	for _, p := range res.Proposals {
		if p.Rule == "empty_error_block" && p.Path == "job.py" {
			found = true
		}
	}
	if !found {
		t.Fatalf("bare except not flagged: %+v", res.Proposals)
	}

	if code := s4get(t, srv, "/api/selfreview?project=../x", &res); code != 400 {
		t.Fatalf("bad project name must be 400, got %d", code)
	}
	if code := s4get(t, srv, "/api/selfreview?project=ghost", &res); code != 404 {
		t.Fatalf("unknown project must be 404, got %d", code)
	}
	var dec map[string]any
	if code := s4post(t, srv, "/api/selfreview/decide", `{"id":"nothex","action":"approve"}`, &dec); code != 400 {
		t.Fatalf("bad id must be 400, got %d", code)
	}
	if code := s4post(t, srv, "/api/selfreview/decide", `{"id":"0123456789abcdef","action":"delete"}`, &dec); code != 400 {
		t.Fatalf("bad action must be 400, got %d", code)
	}
}

// When the source is not shipped with the build, the endpoint says so instead of
// inventing proposals.
func TestSelfReviewNoSourceIsHonest(t *testing.T) {
	t.Setenv("COMPANYAPP_SRC", "")
	t.Chdir(t.TempDir()) // no .go files anywhere near: the source is not shipped
	g := testGW(t)
	srv := s4server(t, g)

	// a temp root has no .go files anywhere inside it
	var res selfReviewResponse
	code, body := s4raw(t, srv, "/api/selfreview")
	if code != 200 {
		t.Fatalf("selfreview with no source: %d %s", code, body)
	}
	if err := json.Unmarshal([]byte(body), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Proposals) != 0 || res.Note == "" {
		t.Fatalf("expected an empty honest answer, got %+v", res)
	}
}
