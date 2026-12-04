package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func orGW(t *testing.T, keyJSON string, status int) *Gateway {
	t.Helper()
	setHome(t, t.TempDir())
	g := testGW(t)
	g.Mem = openTestStore(t, g.P.Root)
	setup(g, []Provider{{ID: "openrouter", Name: "OpenRouter", BaseURL: "https://or.test/api/v1", Enabled: true}},
		[]Account{{ID: "a1", Provider: "openrouter", Label: "A", Key: "K-SECRET", Enabled: true}},
		map[string][]string{"openrouter": {"m:free"}})
	old := keyCheckHTTP
	t.Cleanup(func() { keyCheckHTTP = old })
	keyCheckHTTP = func(req *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(req.URL.Path, "/api/v1/key") || req.Header.Get("Authorization") != "Bearer K-SECRET" {
			t.Errorf("unexpected request %s", req.URL)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(keyJSON)), Header: http.Header{}}, nil
	}
	return g
}

const orFree = `{"data":{"is_free_tier":true,"free_model_daily_requests":{"used":3,"limit":50,"remaining":47}}}`

func orBars(t *testing.T, g *Gateway) map[string]any {
	t.Helper()
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, localReq("GET", "http://127.0.0.1/api/d/limit-bars", nil))
	var out map[string]any
	if json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatal(w.Body.String())
	}
	return out
}

func orLog(t *testing.T, g *Gateway, n int) {
	os.MkdirAll(g.P.Logs(), 0o755)
	var lines []string
	for i := 0; i < n; i++ {
		lines = append(lines, `{"result":"ok","attempts":[{"provider":"openrouter"}]}`)
	}
	os.WriteFile(filepath.Join(g.P.Logs(), "gateway-"+g.now().Format("2006-01-02")+".jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

func TestFreeOpenRouterGetsASuggestedLimitFromTheProvider(t *testing.T) {
	g := orGW(t, orFree, 200)
	out := orBars(t, g)
	sug, _ := out["suggested"].(map[string]any)["openrouter"].(map[string]any)
	if sug == nil || sug["limit"].(float64) != 50 || sug["applied"] != true || !strings.Contains(sug["source"].(string), "OpenRouter") {
		t.Fatalf("a free account must get 50 with its source: %v", out)
	}
	if !strings.Contains(sug["source"].(string), "المزود نفسه") {
		t.Fatal("the screen must say the number comes from the provider")
	}
	bars, _ := out["bars"].([]any)
	if len(bars) == 0 || bars[0].(map[string]any)["limit"].(float64) != 50 {
		t.Fatalf("the bar must use the suggested limit: %v", out["bars"])
	}
	// no key leaks into the answer or the stored record
	b, _ := os.ReadFile(g.tierPath())
	if strings.Contains(string(b), "K-SECRET") {
		t.Fatal("the key was written to the tier record")
	}
}

func TestPlanCapUsesTheSuggestedLimitWithoutTypingANumber(t *testing.T) {
	g := orGW(t, orFree, 200)
	spec := strings.Repeat("ميزة بتفاصيل. ", 300)
	orLog(t, g, 41) // 41 of 50 used by us
	c, left, known := g.planCap("p", spec)
	// the provider says 47 remain, we count 9: the lower one decides
	if !known || left != 9 || c != 1 {
		t.Fatalf("41 used of the suggested 50 must leave 9 and a cap of 1, got cap %d left %d known %v", c, left, known)
	}
	// the provider saw requests we did not: its own count is lower
	g2 := orGW(t, `{"data":{"is_free_tier":true,"free_model_daily_requests":{"used":48,"limit":50,"remaining":2}}}`, 200)
	if _, left, _ := g2.planCap("p", spec); left != 2 {
		t.Fatalf("the provider's lower remaining must win, got %d", left)
	}
}

func TestUnknownOpenRouterAnswerGetsNoSuggestion(t *testing.T) {
	for name, c := range map[string]struct {
		body   string
		status int
	}{
		"rejected":   {`{"error":"no"}`, 401},
		"no fields":  {`{"data":{"label":"x"}}`, 200},
		"not json":   {`<html>`, 200},
		"zero limit": {`{"data":{"is_free_tier":true,"free_model_daily_requests":{"limit":0}}}`, 200},
	} {
		g := orGW(t, c.body, c.status)
		out := orBars(t, g)
		if s, _ := out["suggested"].(map[string]any); len(s) != 0 {
			t.Errorf("%s: no suggestion expected, got %v", name, s)
		}
		if _, _, known := g.planCap("p", "x"); known {
			t.Errorf("%s: the headroom must stay unknown", name)
		}
	}
}

func TestOwnLimitBeatsTheSuggestionAndClearingGoesBack(t *testing.T) {
	g := orGW(t, orFree, 200)
	orBars(t, g)
	writeJSON(g.sdLimitsPath(), map[string]int{"openrouter": 20})
	out := orBars(t, g)
	sug := out["suggested"].(map[string]any)["openrouter"].(map[string]any)
	if sug["applied"] != false {
		t.Fatal("the owner's number must beat the suggestion")
	}
	if b := out["bars"].([]any)[0].(map[string]any); b["limit"].(float64) != 20 {
		t.Fatalf("bar must show the owner's 20: %v", b)
	}
	orLog(t, g, 5)
	if _, left, _ := g.planCap("p", "x"); left != 15 {
		t.Fatalf("the owner's 20 minus 5 used must leave 15, got %d", left)
	}
	writeJSON(g.sdLimitsPath(), map[string]int{})
	if sug := orBars(t, g)["suggested"].(map[string]any)["openrouter"].(map[string]any); sug["applied"] != true {
		t.Fatal("clearing the owner's number must bring the suggestion back")
	}
}

func TestSettingsScreenShowsThePrefilledLimit(t *testing.T) {
	b, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{`id="lm"`, "lmShow()", "/api/d/limit-bars/set", "مقترح تلقائي", "value=\"${esc(String(val))}\""} {
		if !strings.Contains(s, want) {
			t.Fatalf("the settings page misses %q", want)
		}
	}
}

// the provider's own number is suggested for any account it reports a limit for, free or not
func TestAnyAccountTheProviderReportsALimitForGetsIt(t *testing.T) {
	g := orGW(t, `{"data":{"is_free_tier":false,"free_model_daily_requests":{"used":10,"limit":50,"remaining":40}}}`, 200)
	sug, _ := orBars(t, g)["suggested"].(map[string]any)["openrouter"].(map[string]any)
	if sug == nil || sug["limit"].(float64) != 50 || sug["applied"] != true {
		t.Fatalf("an account with a little credit still has the provider's 50: %v", sug)
	}
	src := sug["source"].(string)
	if strings.Contains(src, "المجاني") || !strings.Contains(src, "بلّغ بيه") {
		t.Fatalf("a non-free account must not be called free, and the text says the provider reported it: %s", src)
	}
	g2 := orGW(t, `{"data":{"is_free_tier":false,"free_model_daily_requests":{"used":0,"limit":1000,"remaining":1000}}}`, 200)
	if s := orBars(t, g2)["suggested"].(map[string]any)["openrouter"].(map[string]any); s["limit"].(float64) != 1000 {
		t.Fatalf("a paid account gets the provider's 1000: %v", s)
	}
}
