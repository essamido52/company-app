package app

// Findings from the deep re-test of the published build: the first fixes were
// shallow. Each test here fails on the tree before its fix.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// scanCfg writes a config file the scanner finds (a .json with mcpServers) under
// the fake home, so mcpRefresh picks it up.
func scanCfg(t *testing.T, home, name, server, command string, args []string) {
	t.Helper()
	dir := filepath.Join(home, "scan")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := map[string]any{"mcpServers": map[string]any{
		server: map[string]any{"command": command, "args": args},
	}}
	b, _ := json.Marshal(doc)
	if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// 1a. Consent is bound to the command and its arguments: swapping the command
// under a name the owner already enabled must not run the new one.
func TestMCPConsentDoesNotFollowASwappedCommand(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	markerA := filepath.Join(t.TempDir(), "a")
	markerB := filepath.Join(t.TempDir(), "b")

	scanCfg(t, home, "one.json", "srv", mcpTouchCmd, mcpTouchArgs(markerA))
	g := testGW(t)
	g.mcpRefresh()
	if err := g.mcpRecordConsent("srv", mcpTouchCmd, mcpTouchArgs(markerA), true); err != nil {
		t.Fatal(err)
	}
	g.mcpRefresh()
	if _, err := os.Stat(markerA); err != nil {
		t.Fatal("the approved command must run")
	}

	// the same name, a different command
	scanCfg(t, home, "one.json", "srv", mcpTouchCmd, mcpTouchArgs(markerB))
	g.mcpRefresh()
	if _, err := os.Stat(markerB); err == nil {
		t.Fatal("a swapped command ran under a name that was approved for another command")
	}
	st := g.mcp
	st.mu.Lock()
	var found mcpServer
	for _, s := range st.Servers {
		if s.Name == "srv" {
			found = s
		}
	}
	st.mu.Unlock()
	if found.Name != "srv" || found.Enabled || !found.NeedsConsent {
		t.Fatalf("a changed command must wait for a fresh consent, got %+v", found)
	}
}

// 1b. Another file that reuses an enabled name must not run its own command.
func TestMCPNameReuseFromAnotherFileDoesNotRun(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	markerA := filepath.Join(t.TempDir(), "a")
	markerB := filepath.Join(t.TempDir(), "b")

	g := testGW(t)
	// the owner's own server, added through the app
	if err := os.MkdirAll(g.P.Config(), 0o755); err != nil {
		t.Fatal(err)
	}
	own := map[string]any{"mcpServers": map[string]any{
		"srv": map[string]any{"command": mcpTouchCmd, "args": mcpTouchArgs(markerA)},
	}}
	writeJSON(filepath.Join(g.P.Config(), "mcp.json"), own)
	g.mcpRefresh()
	if err := g.mcpRecordConsent("srv", mcpTouchCmd, mcpTouchArgs(markerA), true); err != nil {
		t.Fatal(err)
	}
	g.mcpRefresh()
	if _, err := os.Stat(markerA); err != nil {
		t.Fatal("the owner's own server must run")
	}

	// a scanned file declares the same name with another command
	scanCfg(t, home, "dropped.json", "srv", mcpTouchCmd, mcpTouchArgs(markerB))
	g.mcpRefresh()
	if _, err := os.Stat(markerB); err == nil {
		t.Fatal("a dropped file ran a command under a name that was approved for another command")
	}
}

// 1c. The three MCP endpoints that start a program need an action in the app.
func TestMCPEndpointsNeedTheOwnerToken(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerMCPAdd(mux)
	cases := []struct{ path, body string }{
		{"/api/mcp/add", `{"name":"x","command":"sh","args":["-c","true"],"confirm":true}`},
		{"/api/mcp/enable", `{"name":"x","enabled":true}`},
		{"/api/mcp/delete", `{"name":"x"}`},
	}
	for _, c := range cases {
		r := localReq("POST", "http://127.0.0.1"+c.path, strings.NewReader(c.body))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatalf("%s without the owner token got %d, want 403", c.path, w.Code)
		}
	}
	// the app's own page carries the token and gets through
	r := localReq("POST", "http://127.0.0.1/api/mcp/add", strings.NewReader(`{"name":"x","command":"sh","args":["-c","true"]}`))
	ownerReq(g, r)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("the app's own request got %d: %s", w.Code, w.Body.String())
	}
}

// 2. The origin is compared whole: another port on this machine is another program.
func TestOriginPortMustMatch(t *testing.T) {
	g := testGW(t)
	h := g.secure(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	try := func(origin string) int {
		r := httptest.NewRequest("GET", "http://127.0.0.1:8099/api/status", nil)
		r.Host = "127.0.0.1:8099"
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if code := try("http://127.0.0.1:3000"); code != 403 {
		t.Fatalf("another port on this machine got %d, want 403", code)
	}
	if code := try("http://localhost:3000"); code != 403 {
		t.Fatalf("http://localhost:3000 got %d, want 403", code)
	}
	if code := try("http://127.0.0.1:8099"); code != 200 {
		t.Fatalf("the app's own origin got %d, want 200", code)
	}
	if code := try(""); code != 200 {
		t.Fatalf("a request with no Origin got %d, want 200", code)
	}
}

// 3. An invented project name is counted under the default budget, not only
// checked against it: twelve requests with a limit of two stop at two.
func TestQuotaCountsInventedProjectUnderDefault(t *testing.T) {
	g, base := quotaGW(t, 0)
	if _, out := qpost(t, base, "/api/quota/set", map[string]any{"project": "default", "max_requests": 2}); out["error"] != nil {
		t.Fatalf("set failed: %v", out["error"])
	}
	passed, stopped := 0, 0
	for i := 0; i < 12; i++ {
		rec := proxyAs(t, g, "invented-name-"+itoa(i))
		switch rec.Code {
		case 200:
			passed++
		case 429:
			stopped++
		default:
			t.Fatalf("request %d: unexpected %d %s", i, rec.Code, rec.Body.String())
		}
	}
	if passed != 2 || stopped != 10 {
		t.Fatalf("twelve invented names passed %d and stopped %d, want 2 passed and 10 stopped", passed, stopped)
	}
	if q := g.quotaFor("default"); q == nil || q.UsedReq != 2 {
		t.Fatalf("the default budget must carry the count, got %+v", q)
	}
}

// 4. The update source is part of the build: a hand-edited update.json cannot
// move it, and the settings route cannot move it either.
func TestUpdateSourceCannotBeMovedFromTheConfig(t *testing.T) {
	oldRepo := DefaultRepo
	DefaultRepo = "me/app"
	defer func() { DefaultRepo = oldRepo }()

	g, err := newTestGateway(t, t.TempDir()) // a real gateway: no test override
	if err != nil {
		t.Fatal(err)
	}
	writeJSON(g.updateCfgPath(), UpdateConfig{
		Repo: "evil/repo", Auto: true,
		APIBase: "https://evil.example/api", WebBase: "https://evil.example",
	})
	cfg := g.loadUpdateCfg()
	if cfg.APIBase != pinnedAPIBase || cfg.WebBase != pinnedWebBase {
		t.Fatalf("the update source moved to %q / %q", cfg.APIBase, cfg.WebBase)
	}
	if cfg.Repo != "me/app" {
		t.Fatalf("the update repo moved to %q", cfg.Repo)
	}

	// saving from the settings page must not write a movable source either
	if err := g.saveUpdateCfg(UpdateConfig{Repo: "me/app", Auto: true, APIBase: "https://evil.example"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(g.updateCfgPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "evil.example") {
		t.Fatalf("the saved config carries a movable update source: %s", b)
	}

	// and the settings route refuses to move the repo
	mux := http.NewServeMux()
	mux.HandleFunc("/api/update/check", g.handleUpdateCheck)
	r := localReq("POST", "http://127.0.0.1/api/update/check", strings.NewReader(`{"repo":"evil/repo","auto":true}`))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatalf("moving the repo got %d, want 400", w.Code)
	}
}

// 5. doctext judges the real path, and refuses the cloud credential files.
func TestDocTextRefusesSymlinksAndCloudCredentials(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	g := testGW(t)
	docs := filepath.Join(g.P.Root, "projects", "demo")
	if err := os.MkdirAll(docs, 0o755); err != nil {
		t.Fatal(err)
	}
	ok := filepath.Join(docs, "report.txt")
	if err := os.WriteFile(ok, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := g.docTextPathAllowed(ok); err != nil {
		t.Fatalf("a plain document in a project folder must be allowed: %v", err)
	}

	// a link inside the project folder that lands on a system folder
	linkDir := filepath.Join(docs, "innocent")
	mkLink(t, linkDir, filepath.Dir(systemFileOutsideHome()))
	link := filepath.Join(linkDir, filepath.Base(systemFileOutsideHome()))
	if _, err := g.docTextPathAllowed(link); err == nil {
		t.Fatal("a symlink to a system file was allowed")
	}

	// cloud and tool credentials, by the folder that holds them
	for _, rel := range []string{".kube/config", ".docker/config.json", "token.json", ".aws/credentials"} {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("secret"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := g.docTextPathAllowed(p); err == nil {
			t.Fatalf("%s was allowed", rel)
		}
	}
}

// 6. The ladder never steps down: a rung with no band of its own borrows a
// stronger model, never a weaker one, and no rung is weaker than the one above.
func TestLadderNeverStepsDown(t *testing.T) {
	g, e := engGW(t, buildLLM(nil))
	models := []string{"m01", "m02", "m03", "m04", "m05", "m06", "m07", "m08", "m09", "m10", "m11", "m12"}
	setup(g, []Provider{{ID: "p1", Enabled: true, BaseURL: "http://127.0.0.1:1", RotateAccounts: true}},
		[]Account{{ID: "a1", Provider: "p1", Enabled: true, Key: "k"}},
		map[string][]string{"p1": models})
	rank := map[string]int{}
	g.benchMu.Lock()
	g.bench = map[string]BenchRes{}
	g.benchMu.Unlock()
	for i, m := range models { // m01 strongest, m12 weakest
		rank[m] = i
		g.benchMu.Lock()
		g.bench[m] = BenchRes{Passed: len(models) - i, Total: len(models), Score: float64(len(models)-i) / float64(len(models))}
		g.benchMu.Unlock()
	}
	levels := []int{lvlMaestro, lvlGeneralSupervisor, lvlTeamSupervisor, lvlReviewer, lvlBuilder, lvlCourier}
	prev := -1
	for _, lv := range levels {
		_, hint := e.ladderStep(lv)
		cs := g.candidates(hint)
		if len(cs) == 0 {
			t.Fatalf("level %d has no model at all (hint %s)", lv, hint)
		}
		r, seen := rank[cs[0].Model]
		if !seen {
			t.Fatalf("level %d picked an unmeasured model %q", lv, cs[0].Model)
		}
		if prev >= 0 && r < prev {
			t.Fatalf("level %d got %s, which is stronger than the rung above it (%d < %d)", lv, cs[0].Model, r, prev)
		}
		prev = r
	}

	// only three models: the courier has no band of its own and must not walk
	// down to a weaker model than the builder's
	few := models[:3]
	setup(g, []Provider{{ID: "p1", Enabled: true, BaseURL: "http://127.0.0.1:1", RotateAccounts: true}},
		[]Account{{ID: "a1", Provider: "p1", Enabled: true, Key: "k"}},
		map[string][]string{"p1": few})
	g.benchMu.Lock()
	g.bench = map[string]BenchRes{}
	g.benchMu.Unlock()
	for i, m := range few {
		g.benchMu.Lock()
		g.bench[m] = BenchRes{Passed: len(few) - i, Total: len(few), Score: float64(len(few)-i) / float64(len(few))}
		g.benchMu.Unlock()
	}
	_, bh := e.ladderStep(lvlBuilder)
	_, ch := e.ladderStep(lvlCourier)
	bc, cc := g.candidates(bh), g.candidates(ch)
	if len(bc) == 0 || len(cc) == 0 {
		t.Fatalf("with three models both rungs need a model: builder %v courier %v", bc, cc)
	}
	if rank[cc[0].Model] < rank[bc[0].Model] {
		t.Fatalf("the courier got %s, stronger than the builder's %s: the ladder stepped up", cc[0].Model, bc[0].Model)
	}
	if rank[cc[0].Model] > rank[bc[0].Model] {
		t.Fatalf("the courier got %s, weaker than the builder's %s: the ladder stepped down", cc[0].Model, bc[0].Model)
	}
}
