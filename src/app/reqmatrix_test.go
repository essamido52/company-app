package app

// Tests for the requirement matrix rows that had no test: provider and account
// switching, and the Puter account rotation the defaults turn on.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A04b: when every account of one provider is limited, the next provider serves.
func TestEveryAccountLimitedMovesToTheNextProvider(t *testing.T) {
	limited := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models" || r.URL.Path == "/v1/models" {
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "deepseek-v3"}}})
			return
		}
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(429)
		w.Write([]byte(`{"error":{"message":"rate limited"}}`))
	}))
	defer limited.Close()
	good := httptest.NewServer(ok("qwen3-coder-480b"))
	defer good.Close()

	g := testGW(t)
	setup(g, []Provider{
		{ID: "pa", BaseURL: limited.URL, Enabled: true, LimitScope: "account", RotateAccounts: true, CooldownSec: 60},
		{ID: "pb", BaseURL: good.URL, Enabled: true, LimitScope: "model", RotateAccounts: true, CooldownSec: 60},
	}, []Account{
		{ID: "a1", Provider: "pa", Label: "A1", Key: "K1", Enabled: true},
		{ID: "a2", Provider: "pa", Label: "A2", Key: "K2", Enabled: true},
		{ID: "b1", Provider: "pb", Label: "B1", Key: "K3", Enabled: true},
	}, map[string][]string{"pa": {"deepseek-v3"}, "pb": {"qwen3-coder-480b"}})

	w := post(g, "auto", false)
	if w.Code != 200 {
		t.Fatalf("the request must be served by the next provider: %d %s", w.Code, w.Body.String())
	}
	if body := w.Body.String(); !strings.Contains(body, "qwen3-coder-480b") {
		t.Fatalf("the answer did not come from provider B: %s", body)
	}
}

// A05b: after a model is exhausted on one account, the next account is tried, and
// then the next provider.
func TestModelLimitWalksAccountThenProvider(t *testing.T) {
	var hits []string
	one := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.Header.Get("Authorization"))
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(429)
		w.Write([]byte(`{"error":{"message":"rate limited"}}`))
	}))
	defer one.Close()
	good := httptest.NewServer(ok("qwen3-coder-480b"))
	defer good.Close()

	g := testGW(t)
	setup(g, []Provider{
		{ID: "p1", BaseURL: one.URL, Enabled: true, LimitScope: "model", RotateAccounts: true, CooldownSec: 60},
		{ID: "p2", BaseURL: good.URL, Enabled: true, LimitScope: "model", RotateAccounts: true, CooldownSec: 60},
	}, []Account{
		{ID: "a1", Provider: "p1", Label: "A1", Key: "K1", Enabled: true},
		{ID: "a2", Provider: "p1", Label: "A2", Key: "K2", Enabled: true},
		{ID: "b1", Provider: "p2", Label: "B1", Key: "K3", Enabled: true},
	}, map[string][]string{"p1": {"deepseek-v3"}, "p2": {"qwen3-coder-480b"}})

	w := post(g, "auto", false)
	if w.Code != 200 {
		t.Fatalf("the next provider must serve after both accounts: %d %s", w.Code, w.Body.String())
	}
	if len(hits) < 2 {
		t.Fatalf("both accounts of the first provider must be tried before moving on, saw %d", len(hits))
	}
}

// A02b: the defaults turn rotation on for Puter, and both of its accounts are in
// the rotation list, so a limited one hands over to the next.
func TestPuterAccountsRotate(t *testing.T) {
	var puter *Provider
	for _, p := range defaultProviders() {
		if p.ID == "puter" {
			pp := p
			puter = &pp
		}
	}
	if puter == nil {
		t.Fatal("the Puter provider is missing from the defaults")
	}
	if !puter.RotateAccounts {
		t.Fatal("Puter must rotate between its accounts by default")
	}
	g := testGW(t)
	setup(g, []Provider{*puter}, []Account{
		{ID: "u1", Provider: "puter", Label: "U1", Key: "T1", Enabled: true},
		{ID: "u2", Provider: "puter", Label: "U2", Key: "T2", Enabled: true},
	}, map[string][]string{"puter": {"gpt-4o-mini"}})
	accs := g.usableAccounts(*puter)
	if len(accs) != 2 {
		t.Fatalf("both Puter accounts must be in the rotation, got %d", len(accs))
	}
	// and a limited first account leaves the second one usable
	g.setCooldown(*puter, accs[0], "gpt-4o-mini", time.Minute, true)
	if !g.coolUntil(*puter, accs[0], "gpt-4o-mini").After(g.now()) {
		t.Fatal("the limited account must be cooling down")
	}
	if g.coolUntil(*puter, accs[1], "gpt-4o-mini").After(g.now()) {
		t.Fatal("the second Puter account must still be usable")
	}
}

// A01: the program creates no accounts and offers no proxy or VPN. The owner makes
// every account by hand on their own machine, so no route may exist that would do
// it for them.
func TestNoProxyVpnOrAccountGenerationRoutes(t *testing.T) {
	g := testGW(t)
	_ = g.Handler() // registers every route
	banned := []string{"proxy", "vpn", "otp", "captcha", "signup", "register-account", "generate-account", "account/generate"}
	for _, p := range g.apiRoutes {
		low := strings.ToLower(p)
		for _, b := range banned {
			if strings.Contains(low, b) {
				t.Fatalf("the app exposes %q, which A01 forbids (no proxy, no VPN, no account generation)", p)
			}
		}
	}
	if len(g.apiRoutes) < 50 {
		t.Fatalf("the route list looks incomplete (%d routes), the check above would prove nothing", len(g.apiRoutes))
	}
}

// uiPage reads the page the program actually serves.
func uiPage(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A30: design 2 is a dark page with green and blue accents on black.
func TestDarkPaletteIsGreenAndBlueOnBlack(t *testing.T) {
	page := uiPage(t)
	vars := map[string]string{}
	for _, m := range regexp.MustCompile(`--([a-z0-9]+)\s*:\s*(#[0-9a-fA-F]{6})`).FindAllStringSubmatch(page, -1) {
		if _, seen := vars[m[1]]; !seen {
			vars[m[1]] = strings.ToLower(m[2])
		}
	}
	bg, ok := vars["bg"]
	if !ok {
		t.Fatal("the page has no --bg colour")
	}
	r, g, b := hexRGB(bg)
	if r > 0x30 || g > 0x30 || b > 0x30 {
		t.Fatalf("the page background %s is not a dark near-black", bg)
	}
	green, blue := false, false
	for _, c := range vars {
		r, g, b := hexRGB(c)
		if g > 0x80 && g > r && g > b {
			green = true
		}
		if b > 0x40 && b >= r && b >= g && !(r == g && g == b) {
			blue = true
		}
	}
	if !green || !blue {
		t.Fatalf("the palette needs a green and a blue accent, green=%v blue=%v", green, blue)
	}
}

// A31: motion and a pulse, not a static page.
func TestPageHasMotion(t *testing.T) {
	page := uiPage(t)
	if n := strings.Count(page, "@keyframes"); n < 1 {
		t.Fatal("the page has no keyframes at all")
	}
	if !strings.Contains(page, "animation:") && !strings.Contains(page, "animation :") {
		t.Fatal("the keyframes are never applied with an animation property")
	}
}

// A32: voice input through the browser's own speech recognition.
func TestVoiceInputUsesBrowserSpeechRecognition(t *testing.T) {
	page := uiPage(t)
	if !strings.Contains(page, "SpeechRecognition") || !strings.Contains(page, "webkitSpeechRecognition") {
		t.Fatal("voice input must use the browser's SpeechRecognition with the webkit fallback")
	}
	if !strings.Contains(strings.ToLower(page), "mic") && !strings.Contains(page, "ميكروفون") {
		t.Fatal("there is no microphone control on the page")
	}
}

// hexRGB turns "#rrggbb" into three numbers.
func hexRGB(h string) (int, int, int) {
	if len(h) != 7 {
		return 0, 0, 0
	}
	v, err := strconv.ParseInt(h[1:], 16, 32)
	if err != nil {
		return 0, 0, 0
	}
	return int(v>>16) & 0xff, int(v>>8) & 0xff, int(v) & 0xff
}

// A09: no token cap per step. The request that reaches the provider must not carry
// a max_tokens limit the program invented for it.
func TestNoPerStepTokenCap(t *testing.T) {
	var got []byte
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = b
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"تمام"}}],"usage":{"total_tokens":3}}`))
	}))
	defer up.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "p1", BaseURL: up.URL, Enabled: true, LimitScope: "model", RotateAccounts: true}},
		[]Account{{ID: "a1", Provider: "p1", Label: "A", Key: "K", Enabled: true}},
		map[string][]string{"p1": {"deepseek-v3"}})
	w := post(g, "deepseek-v3", false)
	if w.Code != 200 {
		t.Fatalf("the call must reach the provider: %d %s", w.Code, w.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(got, &body); err != nil {
		t.Fatalf("the provider received a body that is not JSON: %s", got)
	}
	if v, ok := body["max_tokens"]; ok {
		t.Fatalf("the program put a per-step token cap on the request: max_tokens=%v", v)
	}
}

// A28: the page has the button that brings a packed file back as readable text,
// and it calls the restore route.
func TestRestoreReadingButtonIsWired(t *testing.T) {
	page := uiPage(t)
	if !strings.Contains(page, "function viewF(") {
		t.Fatal("the page has no viewF handler for restoring a file as text")
	}
	if !strings.Contains(page, "/api/store/view?path=") {
		t.Fatal("viewF does not call the restore route")
	}
	if !strings.Contains(page, "اعرض") {
		t.Fatal("there is no visible button for restoring the reading view")
	}
}

// A06c: through the real gateway, a limit on the provider is waited out and the
// work continues by itself, with no second start.
func TestRealGatewayWaitsForTheLimitThenContinues(t *testing.T) {
	var calls int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"data":[{"id":"deepseek-v3"}]}`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		if atomic.AddInt32(&calls, 1) <= 2 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(429)
			w.Write([]byte(`{"error":{"message":"rate limited"}}`))
			return
		}
		content := goodCode
		if strings.Contains(string(b), "مراجع مستقل") {
			content = "VERDICT: PASS"
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": content}}}})
	}))
	defer up.Close()

	g, e := engGW(t, nil)
	e.llm = g.chatLLM // the real path: the engine talks to the gateway, not a stub
	e.realLLM = false
	setup(g, []Provider{{ID: "p1", BaseURL: up.URL, Enabled: true, LimitScope: "model", RotateAccounts: true, CooldownSec: 1}},
		[]Account{{ID: "a1", Provider: "p1", Label: "A", Key: "K", Enabled: true}},
		map[string][]string{"p1": {"deepseek-v3"}})
	dir := filepath.Join(g.P.Root, "projects", "w")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "SPEC.md"), []byte("spec"), 0o644)
	os.WriteFile(filepath.Join(dir, ".spec-approved"), []byte(specHash([]byte("spec"))), 0o644)
	g.Mem.ImportPlan("w", "# p\n1. اعمل Add\n")
	e.Start("w")
	sawWait := false
	for end := time.Now().Add(120 * time.Second); time.Now().Before(end) && e.State("w").Status != "done"; {
		st := e.State("w").Status
		if st == "waiting" || st == "paused" {
			sawWait = true
		}
		time.Sleep(10 * time.Millisecond)
	}
	if e.State("w").Status != "done" {
		t.Fatalf("the run must continue by itself after the limit: %+v", e.State("w"))
	}
	if !sawWait {
		t.Fatal("the run must show it is waiting for the limit instead of failing")
	}
	if atomic.LoadInt32(&calls) < 3 {
		t.Fatalf("the provider must have been retried after the limit, saw %d calls", calls)
	}
}

// A29: design 1 is a sidebar with the program's sections next to the main area.
func TestSidebarHoldsTheSections(t *testing.T) {
	page := uiPage(t)
	if !strings.Contains(page, `class="side"`) || !strings.Contains(page, `id="nav"`) {
		t.Fatal("the page has no sidebar with a navigation block")
	}
	if !strings.Contains(page, `class="main"`) {
		t.Fatal("the page has no main area next to the sidebar")
	}
	m := regexp.MustCompile(`(?s)const NAV=\[(.*?)\];`).FindStringSubmatch(page)
	if m == nil {
		t.Fatal("the navigation list is not defined")
	}
	items := strings.Count(m[1], "['")
	if items < 6 {
		t.Fatalf("the sidebar carries %d sections, too few for the whole program", items)
	}
}

// A07: a checkpoint is saved when the run stops, so the accepted work is known.
func TestCheckpointSavedWhenTheRunStops(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"data":[{"id":"deepseek-v3"}]}`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "Sub") { // the second item never succeeds
			w.WriteHeader(500)
			w.Write([]byte(`{"error":{"message":"boom"}}`))
			return
		}
		content := goodCode
		if strings.Contains(string(b), "مراجع مستقل") {
			content = "VERDICT: PASS"
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": content}}}})
	}))
	defer up.Close()

	g, e := engGW(t, nil)
	e.llm = g.chatLLM
	e.realLLM = false
	e.MaxTry = 1
	setup(g, []Provider{{ID: "p1", BaseURL: up.URL, Enabled: true, LimitScope: "model", RotateAccounts: true, CooldownSec: 1}},
		[]Account{{ID: "a1", Provider: "p1", Label: "A", Key: "K", Enabled: true}},
		map[string][]string{"p1": {"deepseek-v3"}})
	dir := filepath.Join(g.P.Root, "projects", "w")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "SPEC.md"), []byte("spec"), 0o644)
	os.WriteFile(filepath.Join(dir, ".spec-approved"), []byte(specHash([]byte("spec"))), 0o644)
	g.Mem.ImportPlan("w", "# p\n1. اعمل Add\n2. اعمل Sub\n")
	e.Start("w")
	// the run is over when it is neither running nor waiting; item 1 builds, runs the
	// gates and a review first, which is slow on a loaded Windows runner
	for end := time.Now().Add(120 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if st := e.State("w").Status; st != "running" && st != "waiting" {
			break
		}
	}
	if st := e.State("w").Status; st == "running" || st == "waiting" {
		t.Fatalf("the run did not stop within 120s: %+v", e.State("w"))
	}
	cp, err := g.Mem.LatestCheckpoint("w")
	if err != nil || cp == nil {
		t.Fatalf("no checkpoint was saved when the run stopped: %v", err)
	}
	if cp.Item < 1 {
		t.Fatalf("the checkpoint does not name the accepted item: %+v", cp)
	}
}

// A16: the project languages the code supports. codeExt is the list of source
// languages the gates read; every one of them must really be picked up.
func TestEverySupportedLanguageIsRead(t *testing.T) {
	dir := t.TempDir()
	for ext := range codeExt {
		name := filepath.Join(dir, "f"+ext)
		if err := os.WriteFile(name, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files, err := loadSources(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, f := range files {
		got[f.Ext] = true
	}
	for ext := range codeExt {
		if !got[ext] {
			t.Fatalf("the gates never see %s files, so that language is not supported", ext)
		}
	}
	// the sandbox images cover the three languages whose toolchains the program runs
	for _, lang := range []string{"go", "python", "node"} {
		if sandboxImages[lang] == "" {
			t.Fatalf("no sandbox image for %s", lang)
		}
	}
}

// A19: every provider the defaults call free is switched on and carries the steps
// the owner needs to get a free key.
func TestFreeTierProvidersAreReady(t *testing.T) {
	free := 0
	for _, p := range defaultProviders() {
		if p.FreeFilter == "" {
			continue
		}
		if p.ID == "custom" {
			continue // your own local gateway: nothing to sign up for
		}
		if p.ID == pollProviderID {
			// keyless: it has no signup, only a docs link; it ships ON by the owner's decision
			// and is held to light work by its tier (TestPollinationsShipsOnLightAndKeyless)
			continue
		}
		free++
		if p.FreeFilter != "all" && p.FreeFilter != "openrouter_free" {
			t.Fatalf("%s has an unknown free filter %q", p.ID, p.FreeFilter)
		}
		if !p.Enabled {
			t.Fatalf("%s has a free tier but ships disabled", p.ID)
		}
		if p.Signup == "" || p.Steps == "" || p.Unlocks == "" {
			t.Fatalf("%s has a free tier but no signup link or steps", p.ID)
		}
	}
	if free < 8 {
		t.Fatalf("only %d free-tier providers are configured", free)
	}
}
