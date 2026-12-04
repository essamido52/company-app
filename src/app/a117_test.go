package app

// Group (أ): closing the tested-but-unproven backlog rows with real tests.
// Each test names the coverage-map row it proves. No stubs standing in for the
// thing under test: failover order goes through the real candidates list, the
// webhook/backup/import/translate/discovery tests go through the real HTTP
// handlers, and the model calls hit a local fake provider server.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// firstUsable walks the real candidates list and returns the first candidate
// that is not cooled, the same choice the router makes for a request.
func firstUsable(t *testing.T, g *Gateway, kind string) (acc, model, prov string) {
	t.Helper()
	for _, c := range g.candidates(kind) {
		if g.now().Before(g.coolUntil(c.Prov, c.Acc, c.Model)) {
			continue
		}
		return c.Acc.ID, c.Model, c.Prov.ID
	}
	return "", "", ""
}

// Row 20: a per-account limit moves to the next account, and when every account
// of the provider is exhausted it moves to the next provider.
func TestPerAccountLimitFallsToNextProvider(t *testing.T) {
	g := testGW(t)
	g.Tiers = []TierRule{{Match: "^m-", Tier: 1}}
	setup(g,
		[]Provider{
			{ID: "p1", Name: "one", Enabled: true, LimitScope: "account", RotateAccounts: true},
			{ID: "p2", Name: "two", Enabled: true, LimitScope: "account", RotateAccounts: true},
		},
		[]Account{
			{ID: "a1", Provider: "p1", Enabled: true, Key: "k1"},
			{ID: "a2", Provider: "p1", Enabled: true, Key: "k2"},
			{ID: "b1", Provider: "p2", Enabled: true, Key: "k3"},
		},
		map[string][]string{"p1": {"m-big"}, "p2": {"m-big"}},
	)
	if a, _, _ := firstUsable(t, g, "auto"); a != "a1" {
		t.Fatalf("before any limit the first account serves, got %s", a)
	}
	g.setCooldown(provOf(g, "p1"), Account{ID: "a1", Provider: "p1"}, "m-big", time.Minute, false)
	if a, _, _ := firstUsable(t, g, "auto"); a != "a2" {
		t.Fatalf("one account limited: the next account of the same provider serves, got %s", a)
	}
	g.setCooldown(provOf(g, "p1"), Account{ID: "a2", Provider: "p1"}, "m-big", time.Minute, false)
	a, _, p := firstUsable(t, g, "auto")
	if p != "p2" || a != "b1" {
		t.Fatalf("the whole provider limited: the next provider serves, got %s on %s", a, p)
	}
}

// Row 21: a per-model limit tries the next model on the same account, then the
// next account, then the next provider.
func TestPerModelChainModelThenAccountThenProvider(t *testing.T) {
	g := testGW(t)
	g.Tiers = []TierRule{{Match: "^m-big", Tier: 1}, {Match: "^m-mid", Tier: 2}}
	setup(g,
		[]Provider{
			{ID: "p1", Name: "one", Enabled: true, LimitScope: "model", RotateAccounts: true},
			{ID: "p2", Name: "two", Enabled: true, LimitScope: "model", RotateAccounts: true},
		},
		[]Account{
			{ID: "a1", Provider: "p1", Enabled: true, Key: "k1"},
			{ID: "a2", Provider: "p1", Enabled: true, Key: "k2"},
			{ID: "b1", Provider: "p2", Enabled: true, Key: "k3"},
		},
		map[string][]string{"p1": {"m-big", "m-mid"}, "p2": {"m-big"}},
	)
	p1 := provOf(g, "p1")
	g.setCooldown(p1, Account{ID: "a1", Provider: "p1"}, "m-big", time.Minute, true)
	if a, m, _ := firstUsable(t, g, "auto"); a != "a1" || m != "m-mid" {
		t.Fatalf("step 1, next model on the same account: got %s/%s", a, m)
	}
	g.setCooldown(p1, Account{ID: "a1", Provider: "p1"}, "m-mid", time.Minute, true)
	if a, _, _ := firstUsable(t, g, "auto"); a != "a2" {
		t.Fatalf("step 2, the account is out of models: the next account serves, got %s", a)
	}
	g.setCooldown(p1, Account{ID: "a2", Provider: "p1"}, "m-big", time.Minute, true)
	g.setCooldown(p1, Account{ID: "a2", Provider: "p1"}, "m-mid", time.Minute, true)
	if a, _, p := firstUsable(t, g, "auto"); p != "p2" || a != "b1" {
		t.Fatalf("step 3, the provider is out: the next provider serves, got %s on %s", a, p)
	}
}

// Row 22: Puter is not an exception. The shipped default config rotates its
// accounts, and a rate limit on one account really moves work to the next.
func TestPuterRotatesAccountsOnLimit(t *testing.T) {
	var puter Provider
	for _, p := range defaultProviders() {
		if p.ID == "puter" {
			puter = p
		}
	}
	if puter.ID == "" {
		t.Fatal("the shipped defaults must include Puter")
	}
	if !puter.RotateAccounts || puter.LimitScope != "account" {
		t.Fatalf("Puter must rotate accounts per account limit, got rotate=%v scope=%q", puter.RotateAccounts, puter.LimitScope)
	}
	g := testGW(t)
	g.Tiers = []TierRule{{Match: "^m-", Tier: 1}}
	setup(g,
		[]Provider{puter},
		[]Account{
			{ID: "a1", Provider: "puter", Enabled: true, Key: "k1"},
			{ID: "a2", Provider: "puter", Enabled: true, Key: "k2"},
		},
		map[string][]string{"puter": {"m-big"}},
	)
	g.setCooldown(provOf(g, "puter"), Account{ID: "a1", Provider: "puter"}, "m-big", time.Minute, false)
	if a, _, _ := firstUsable(t, g, "auto"); a != "a2" {
		t.Fatalf("a Puter rate limit must rotate to the next Puter account, got %s", a)
	}
}

// Row 24: when the limit renews, the work goes on. Router level with the
// gateway's own clock: cool the only strong model, nothing is usable; move
// time past the cooldown and the same model is usable again.
func TestWorkContinuesWhenTheLimitRenews(t *testing.T) {
	base := time.Now()
	g := testGW(t)
	g.Now = func() time.Time { return base }
	g.Tiers = []TierRule{{Match: "^m-big", Tier: 1}}
	setup(g,
		[]Provider{{ID: "p1", Name: "one", Enabled: true, LimitScope: "model", RotateAccounts: true}},
		[]Account{{ID: "a1", Provider: "p1", Enabled: true, Key: "k1"}},
		map[string][]string{"p1": {"m-big"}},
	)
	g.setCooldown(provOf(g, "p1"), Account{ID: "a1", Provider: "p1"}, "m-big", time.Minute, true)
	if a, _, _ := firstUsable(t, g, "auto"); a != "" {
		t.Fatalf("everything is cooled, nothing may serve, got %s", a)
	}
	base = base.Add(2 * time.Minute) // the limit window passed
	if a, m, _ := firstUsable(t, g, "auto"); a != "a1" || m != "m-big" {
		t.Fatalf("after the limit renews the same model must serve again, got %s/%s", a, m)
	}
}

// Row 33: a newly discovered free model is routable immediately, without a
// restart. The discovery path writes the live model list; the router reads it.
func TestNewFreeModelIsRoutedImmediately(t *testing.T) {
	g := testGW(t)
	g.Tiers = []TierRule{{Match: "^m-", Tier: 1}}
	setup(g,
		[]Provider{{ID: "p1", Name: "one", Enabled: true, LimitScope: "model", RotateAccounts: true}},
		[]Account{{ID: "a1", Provider: "p1", Enabled: true, Key: "k1"}},
		map[string][]string{"p1": {"m-old"}},
	)
	if n := len(g.candidates("auto")); n != 1 {
		t.Fatalf("one model known, one candidate expected, got %d", n)
	}
	// the same write the refresh/discovery path does (models.go assigns g.Models[pid])
	g.mu.Lock()
	g.Models["p1"] = append(g.Models["p1"], "m-new")
	g.mu.Unlock()
	found := false
	for _, c := range g.candidates("auto") {
		if c.Model == "m-new" {
			found = true
		}
	}
	if !found {
		t.Fatal("a model that appears in the live list must be routable in the same process")
	}
}

// Row 34: image/video models are gated out of the chat lists, and audio,
// embedding, moderation and enterprise models never appear at all.
func TestMediaModelsStayOutOfChat(t *testing.T) {
	g := testGW(t)
	g.Tiers = []TierRule{{Match: "^m-", Tier: 1}}
	useful, media := g.filterUseful([]string{
		"m-text", "m-coder", // useful
		"m-dall-e-3", "m-flux-image", "m-sora-video", // gated media
		"m-whisper-tts", "m-embed-bge", "m-guard-shield", "m-corp-internal", // dropped entirely
	})
	got := strings.Join(useful, ",")
	if !strings.Contains(got, "m-text") || !strings.Contains(got, "m-coder") {
		t.Fatalf("text models must stay, got %v", useful)
	}
	for _, banned := range []string{"dall", "flux", "sora", "whisper", "embed", "guard", "corp"} {
		if strings.Contains(got, banned) {
			t.Fatalf("%q must never reach the chat list: %v", banned, useful)
		}
	}
	if len(media) != 3 {
		t.Fatalf("image and video models move to the gated media list, got %v", media)
	}
}

// Rows 41 + 118: a step interrupted mid-way leaves a draft checkpoint, and the
// next run continues that step instead of starting it over. Engine level.
func TestDraftCheckpointIsContinuedNotRestarted(t *testing.T) {
	g, e := engGW(t, buildLLM(nil))
	s5Project(t, g, "p9", 1)
	if _, err := g.Mem.SaveCheckpoint("p9", 1, "شغل متقطع في نص النقطة", "draft"); err != nil {
		t.Fatal(err)
	}
	if err := e.Start("p9"); err != nil {
		t.Fatal(err)
	}
	defer e.StopAll()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		ev, _ := e.Events("p9", 0, 200)
		for _, x := range ev {
			if strings.Contains(x.Text, "مسودة محفوظة") || strings.Contains(x.Text, "هنكملها") {
				return // the run said it is continuing the saved draft
			}
		}
		s := e.State("p9")
		if s.Status == "done" || s.Status == "blocked" {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("the run never said it is continuing the saved draft: the checkpoint would be wasted")
}

// Row 158: importing a folder from the device as a project, through the real
// endpoint, inside the default closed access mode.
func TestImportFolderIntoProject(t *testing.T) {
	setHome(t, t.TempDir())
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerFolderImport(mux)
	src := filepath.Join(g.P.Root, "projects", "_incoming")
	os.MkdirAll(src, 0o755)
	os.WriteFile(filepath.Join(src, "main.py"), []byte("print('hi')\n"), 0o644)
	post := func(v any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(v)
		r := httptest.NewRequest(http.MethodPost, "/api/projects/import-folder", bytes.NewReader(b))
		r.Header.Set("X-Zaynox-UI", "1")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	if w := post(map[string]any{"project": "demo", "path": src}); w.Code != 200 {
		t.Fatalf("import failed: %d %s", w.Code, w.Body)
	}
	if b, err := os.ReadFile(filepath.Join(g.P.Root, "projects", "demo", "main.py")); err != nil || !strings.Contains(string(b), "hi") {
		t.Fatalf("the folder must land in the project, err=%v", err)
	}
	// a folder outside the allowed roots is refused in the default mode
	outside := t.TempDir()
	if w := post(map[string]any{"project": "demo2", "path": outside}); w.Code == 200 {
		t.Fatal("a folder outside the access roots must be refused in the default mode")
	}
}

// Row 168: instant translation, Arabic to English and English to Arabic,
// decided from the text itself, one model call per press, through the real
// endpoint against a local fake provider.
func TestTranslateEndpointBothDirections(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"translated text"}}]}`))
	}))
	defer srv.Close()
	setHome(t, t.TempDir())
	g := testGW(t)
	g.Tiers = []TierRule{{Match: "^m-", Tier: 1}}
	setup(g,
		[]Provider{{ID: "custom", Name: "Custom", Enabled: true, BaseURL: srv.URL}},
		[]Account{{ID: "a1", Provider: "custom", Key: "k", Enabled: true}},
		map[string][]string{"custom": {"m-1"}},
	)
	mux := http.NewServeMux()
	g.registerTranslate(mux)
	tr := func(text string) (int, map[string]any) {
		b, _ := json.Marshal(map[string]string{"text": text})
		r := httptest.NewRequest(http.MethodPost, "/api/translate", bytes.NewReader(b))
		r.Header.Set("X-Zaynox-UI", "1")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	code, out := tr("مرحبا بالعالم")
	if code != 200 || out["to"] != "الإنجليزي" || out["translation"] == "" {
		t.Fatalf("arabic input: %d %v", code, out)
	}
	code, out = tr("hello world")
	if code != 200 || out["to"] != "العربي" {
		t.Fatalf("english input: %d %v", code, out)
	}
	if code, _ = tr("   "); code != 400 {
		t.Fatalf("empty text must be refused, got %d", code)
	}
	if calls != 2 {
		t.Fatalf("one model call per press, got %d", calls)
	}
}

// Row 186: backup to a flash drive writes the zip to the chosen folder, and
// refuses a folder inside the projects tree (it must not back itself up).
func TestBackupDriveWritesZipToChosenFolder(t *testing.T) {
	setHome(t, t.TempDir())
	g := testGW(t)
	os.MkdirAll(filepath.Join(g.P.Root, "projects", "demo"), 0o755)
	os.WriteFile(filepath.Join(g.P.Root, "projects", "demo", "a.txt"), []byte("data"), 0o644)
	mux := http.NewServeMux()
	g.registerBackupDrive(mux)
	post := func(p string) *httptest.ResponseRecorder {
		b, _ := json.Marshal(map[string]string{"path": p})
		r := httptest.NewRequest(http.MethodPost, "/api/backup/drive", bytes.NewReader(b))
		r.Header.Set("X-Zaynox-UI", "1")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	drive := t.TempDir()
	if w := post(drive); w.Code != 200 {
		t.Fatalf("backup failed: %d %s", w.Code, w.Body)
	}
	matches, _ := filepath.Glob(filepath.Join(drive, "zaynox-backup-*.zip"))
	if len(matches) != 1 {
		t.Fatalf("exactly one backup zip must land in the chosen folder, got %v", matches)
	}
	if w := post(filepath.Join(g.P.Root, "projects")); w.Code != 400 {
		t.Fatal("a folder inside the projects tree must be refused")
	}
	if w := post(filepath.Join(drive, "not-there")); w.Code != 400 {
		t.Fatal("a missing folder must be refused")
	}
}

// Row 195: bulk enable/disable, one request, one save, unknown ids reported.
func TestAccountsToggleBulk(t *testing.T) {
	setHome(t, t.TempDir())
	g := testGW(t)
	setup(g,
		[]Provider{{ID: "p1", Name: "one", Enabled: true}},
		[]Account{
			{ID: "a1", Provider: "p1", Enabled: true, Key: "k1"},
			{ID: "a2", Provider: "p1", Enabled: true, Key: "k2"},
			{ID: "a3", Provider: "p1", Enabled: true, Key: "k3"},
		},
		map[string][]string{"p1": {"m1"}},
	)
	mux := http.NewServeMux()
	g.registerBulkToggle(mux)
	post := func(v any) (int, map[string]any) {
		b, _ := json.Marshal(v)
		r := httptest.NewRequest(http.MethodPost, "/api/accounts/toggle-bulk", bytes.NewReader(b))
		r.Header.Set("X-Zaynox-UI", "1")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	code, out := post(map[string]any{"ids": []string{"a1", "a2"}, "enabled": false})
	if code != 200 || out["changed"] != float64(2) {
		t.Fatalf("bulk disable: %d %v", code, out)
	}
	for _, a := range g.Accounts {
		want := a.ID == "a3"
		if a.Enabled != want {
			t.Fatalf("account %s enabled=%v, want %v", a.ID, a.Enabled, want)
		}
	}
	_, out = post(map[string]any{"ids": []string{"a1", "nope"}, "enabled": true})
	if out["changed"] != float64(1) || out["missing"] != float64(1) {
		t.Fatalf("re-enable with an unknown id: %v", out)
	}
	if code, _ := post(map[string]any{"ids": []string{}, "enabled": true}); code != 400 {
		t.Fatal("an empty selection must be refused")
	}
}

// Row 104: free-model discovery reads the public OpenRouter catalog without
// any key and keeps only the :free models.
func TestFreeModelsDiscoveryFiltersFreeSuffix(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("the public catalog must be read without any key")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[
			{"id":"vendor/great:free","name":"Great Free","context_length":32000},
			{"id":"vendor/paid","name":"Paid","context_length":128000},
			{"id":"vendor/other:free","name":"Other Free","context_length":8000}
		]}`))
	}))
	defer srv.Close()
	old := freeModelsURL
	freeModelsURL = srv.URL
	defer func() { freeModelsURL = old }()
	freeModels.c = freeModelCache{}
	setHome(t, t.TempDir())
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerExtras(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/discover/free-models", nil))
	if w.Code != 200 {
		t.Fatalf("discovery failed: %d %s", w.Code, w.Body)
	}
	var out struct {
		Count  int `json:"count"`
		Models []struct {
			ID string `json:"id"`
		} `json:"models"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Count != 2 || len(out.Models) != 2 {
		t.Fatalf("only the :free models may come back, got %v", out)
	}
	for _, m := range out.Models {
		if !strings.HasSuffix(m.ID, ":free") {
			t.Fatalf("a paid model slipped through: %s", m.ID)
		}
	}
	if out.Models[0].ID != "vendor/great:free" {
		t.Fatalf("the biggest context comes first, got %v", out.Models)
	}
}

// Row 72, corrected after the lockout: one minute was still too fast. GitHub allows 60
// unauthenticated requests an hour, so a minute-by-minute check used the whole budget and
// locked the app out of its own update path. The floor is now minutes, the error backoff is
// longer, and a rate-limit answer pauses checks (TestRateLimitPausesChecks).
func TestUpdateCheckIntervalRespectsTheRateLimit(t *testing.T) {
	if updateCheckFloor < 10*time.Minute {
		t.Fatalf("the automatic check floor is %v, too fast for 60 requests an hour", updateCheckFloor)
	}
	if updateCheckBackoff <= updateCheckFloor {
		t.Fatalf("the error backoff (%v) must be longer than the normal interval (%v)", updateCheckBackoff, updateCheckFloor)
	}
	if rateLimitFallback < updateCheckFloor || rateLimitMax > 2*time.Hour {
		t.Fatalf("rate-limit window out of range: fallback %v, max %v", rateLimitFallback, rateLimitMax)
	}
}
