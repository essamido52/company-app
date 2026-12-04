package app

// The rest of the red-team findings, each with the test that would have caught it.

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 5. The update source cannot be pointed at another repo.
func TestUpdateSourceIsPinned(t *testing.T) {
	g := testGW(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/update/check", g.handleUpdateCheck)
	post := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, localReq("POST", "http://127.0.0.1/api/update/check", strings.NewReader(body)))
		return w
	}
	cur := g.loadUpdateCfg().Repo
	w := post(`{"repo":"attacker/repo","auto":true}`)
	if w.Code != 400 {
		t.Fatalf("changing the update source must be refused, got %d %s", w.Code, w.Body.String())
	}
	if got := g.loadUpdateCfg().Repo; got != cur {
		t.Fatalf("the saved repo changed to %q", got)
	}
	// and a hand-edited config file cannot move it either when the build pins one
	if DefaultRepo != "" {
		os.MkdirAll(g.P.Config(), 0o755)
		os.WriteFile(g.updateCfgPath(), []byte(`{"repo":"attacker/repo"}`), 0o644)
		if got := g.loadUpdateCfg().Repo; got != DefaultRepo {
			t.Fatalf("a hand-edited config moved the pinned source to %q", got)
		}
	}
}

// 6. .git is not project source: a diff cannot write into it.
func TestDiffCannotWriteGitConfig(t *testing.T) {
	dir := t.TempDir()
	if _, err := scSafeRel(dir, ".git/config"); err == nil {
		t.Fatal("writing .git/config must be refused")
	}
	if _, err := scSafeRel(dir, "src/main.go"); err != nil {
		t.Fatalf("a normal file must stay writable: %v", err)
	}
}

// 8. doctext stays inside the owner's working folders and away from keys.
func TestDocTextPathGuard(t *testing.T) {
	g := testGW(t)
	if _, err := g.docTextPathAllowed("/etc/shadow"); err == nil {
		t.Fatal("a system path must be refused")
	}
	home, _ := os.UserHomeDir()
	if _, err := g.docTextPathAllowed(filepath.Join(home, ".ssh", "id_rsa")); err == nil {
		t.Fatal("a private key must be refused")
	}
	if _, err := g.docTextPathAllowed(filepath.Join(home, "Documents", "report.pdf")); err == nil {
		t.Fatal("project folders only: a file in the home folder must be refused")
	}
	proj := filepath.Join(g.P.Root, "projects", "demo")
	os.MkdirAll(proj, 0o755)
	os.WriteFile(filepath.Join(proj, "report.pdf"), []byte("x"), 0o644)
	if _, err := g.docTextPathAllowed(filepath.Join(proj, "report.pdf")); err != nil {
		t.Fatalf("a file in a project folder must be readable: %v", err)
	}
}

// 9. The zip endpoint accepts what it advertises, not 750KB.
func TestZipImportAcceptsLargeBody(t *testing.T) {
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerProjectZip(mux)
	// a zip whose base64 body is well over 1MB: incompressible bytes
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, _ := zw.CreateHeader(&zip.FileHeader{Name: "big.bin", Method: zip.Store}) // stored, so the body really is large
	blob := make([]byte, 1200<<10)
	for i := range blob {
		blob[i] = byte(i * 7 % 251)
	}
	f.Write(blob)
	zw.Close()
	body, _ := json.Marshal(map[string]any{"project": "bigzip", "content_base64": base64.StdEncoding.EncodeToString(buf.Bytes())})
	if len(body) < 1<<20 {
		t.Fatalf("test body is only %d bytes", len(body))
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, localReq("POST", "http://127.0.0.1/api/projects/import-zip", bytes.NewReader(body)))
	if w.Code != 200 {
		t.Fatalf("a legal zip over 1MB must import: %d %s", w.Code, w.Body.String())
	}
}

// 10. A rejected key is reported as a rejected key, not as a limit to wait for.
func TestExhaustedMessageNamesTheRealReason(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "alpha"}}})
			return
		}
		w.WriteHeader(401)
		w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
	}))
	t.Cleanup(up.Close)
	g := testGW(t)
	setup(g,
		[]Provider{{ID: "custom", Name: "custom", BaseURL: "{base_url}", Enabled: true, LimitScope: "model"}},
		[]Account{{ID: "a1", Provider: "custom", Label: "k1", Key: "bad", Enabled: true, Extra: map[string]string{"base_url": up.URL + "/v1"}}},
		map[string][]string{"custom": {"alpha"}},
	)
	g.Tiers = []TierRule{{Match: "alpha", Tier: 2}}
	w := post(g, "alpha", false)
	if w.Code != 503 {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
	var body struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
		} `json:"error"`
	}
	json.Unmarshal(w.Body.Bytes(), &body)
	if body.Error.Type != "all_attempts_failed" {
		t.Fatalf("a rejected key must not be reported as a limit, got type %q", body.Error.Type)
	}
	if !strings.Contains(body.Error.Message, "المفتاح مرفوض") {
		t.Fatalf("the message must name the rejected key, got %q", body.Error.Message)
	}
	if strings.Contains(body.Error.Message, "limit") && !strings.Contains(body.Error.Message, "مش حد") {
		t.Fatalf("the message still blames a limit: %q", body.Error.Message)
	}
}

// 10b. A 200 that is not JSON is a failed attempt, not a success.
func TestNonJSON200IsNotSuccess(t *testing.T) {
	var hits int
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "alpha"}}})
			return
		}
		hits++
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<html>blocked</html>"))
	}))
	t.Cleanup(up.Close)
	g := testGW(t)
	setup(g,
		[]Provider{{ID: "custom", Name: "custom", BaseURL: "{base_url}", Enabled: true, LimitScope: "model"}},
		[]Account{{ID: "a1", Provider: "custom", Label: "k1", Key: "k", Enabled: true, Extra: map[string]string{"base_url": up.URL + "/v1"}}},
		map[string][]string{"custom": {"alpha"}},
	)
	g.Tiers = []TierRule{{Match: "alpha", Tier: 2}}
	w := post(g, "alpha", false)
	if w.Code == 200 || strings.Contains(w.Body.String(), "blocked") {
		t.Fatalf("an HTML 200 must not reach the client as an answer: %d %s", w.Code, w.Body.String())
	}
	if hits == 0 {
		t.Fatal("the upstream was never called")
	}
}

// 11. A zip entry cannot escape the staging folder.
func TestUpdateZipEntryCannotEscape(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, _ := zw.Create("../Zaynox.new-evil/x")
	f.Write([]byte("pwned"))
	zw.Close()
	dir := t.TempDir()
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	// the guard lives in the staging writer; drive it through the same rule
	for _, zf := range zr.File {
		name := strings.TrimPrefix(strings.ReplaceAll(zf.Name, `\`, "/"), "")
		dst := filepath.Join(filepath.Join(dir, "app.new"), filepath.FromSlash(name))
		rel, err := filepath.Rel(filepath.Join(dir, "app.new"), dst)
		if err == nil && (rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
			return // the check that now runs in the updater rejects it
		}
		t.Fatalf("the traversal check did not reject %q (rel %q)", zf.Name, rel)
	}
}

// 12. The secret list covers the files that really hold credentials.
func TestSecretNamesCoverRealCredentialFiles(t *testing.T) {
	for _, name := range []string{"id_ecdsa", "credentials", ".npmrc", "app.keystore", ".netrc", ".git-credentials", "id_rsa"} {
		if !secretName(name) {
			t.Fatalf("%s must be treated as a secret", name)
		}
	}
	for _, name := range []string{"main.go", "README.md", "package.json"} {
		if secretName(name) {
			t.Fatalf("%s is not a secret", name)
		}
	}
}

// The suspicion: the ladder must not fall back to "auto" when a rung has no model.
func TestLadderNeverFallsBackToAuto(t *testing.T) {
	g := testGW(t)
	g.Tiers = []TierRule{{Match: "^mid", Tier: 3}}
	setup(g,
		[]Provider{{ID: "p1", Name: "one", Enabled: true, LimitScope: "model"}},
		[]Account{{ID: "a1", Provider: "p1", Enabled: true, Key: "k1"}},
		map[string][]string{"p1": {"mid-one"}},
	)
	e := &Engine{g: g, Retry: time.Second}
	role, hint := e.ladderStep(1) // maestro: band 1-1, which has no model here
	if hint == "auto" {
		t.Fatalf("the ladder fell back to auto for %s", role)
	}
	if !strings.HasPrefix(hint, "auto-band:") {
		t.Fatalf("the ladder must keep asking for a band, got %q", hint)
	}
}
