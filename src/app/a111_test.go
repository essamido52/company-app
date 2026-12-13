package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestAccountCapWarnsButNeverBlocks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":"m-1"}]}`))
	}))
	defer srv.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "custom", Name: "Custom", Enabled: true, BaseURL: srv.URL}}, nil, map[string][]string{})

	// no cap recorded: no warning, nothing invented
	w := call(g, "/api/account/add", map[string]any{"Provider": "custom", "Key": "k1"})
	if w.Code != 200 || strings.Contains(w.Body.String(), "تحذير") {
		t.Fatalf("no cap recorded, no warning: %d %s", w.Code, w.Body.String())
	}
	if w = call(g, "/api/provider/account-limit", map[string]any{"provider": "custom", "max": 1}); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	w = call(g, "/api/account/add", map[string]any{"Provider": "custom", "Key": "k2"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), "تحذير") || !strings.Contains(w.Body.String(), "حد أقصى 1") {
		t.Fatalf("over the recorded cap must warn: %d %s", w.Code, w.Body.String())
	}
	if len(g.Accounts) != 2 {
		t.Fatalf("a warning must not block the add: %d accounts", len(g.Accounts))
	}
	// the cap survives a restart of the gateway object (file), and 0 removes it
	if g.accountLimits()["custom"] != 1 {
		t.Fatal("cap not saved")
	}
	call(g, "/api/provider/account-limit", map[string]any{"provider": "custom", "max": 0})
	if len(g.accountLimits()) != 0 {
		t.Fatal("0 must clear the cap")
	}
	// bad input and no owner token
	if w = call(g, "/api/provider/account-limit", map[string]any{"provider": "nope", "max": 2}); w.Code != 400 {
		t.Fatalf("unknown provider: %d", w.Code)
	}
	r := localReq("POST", "http://127.0.0.1/api/provider/account-limit", strings.NewReader(`{"provider":"custom","max":3}`))
	w2 := httptest.NewRecorder()
	g.Handler().ServeHTTP(w2, r)
	if w2.Code != 403 {
		t.Fatalf("setting a cap needs the owner token: %d", w2.Code)
	}
	if !looksLikeAccountCap("Too many accounts for this IP") || looksLikeAccountCap("rate limit exceeded") {
		t.Fatal("account-cap phrase detection wrong")
	}
}

func TestAccountCapHasASettingsFieldAndShowsInProviderList(t *testing.T) {
	g := testGW(t)
	call(g, "/api/provider/account-limit", map[string]any{"provider": "openrouter", "max": 3})
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, localReq("GET", "http://127.0.0.1/api/status", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"account_cap":3`) {
		t.Fatalf("%d %s", w.Code, w.Body.String()[:min(300, w.Body.Len())])
	}
	b := []byte(readRepoText(t, "ui", "index.html"))
	for _, k := range []string{"saveCap(", "/api/provider/account-limit", "cap_${esc(p.id)}"} {
		if !strings.Contains(string(b), k) {
			t.Errorf("page lacks %s", k)
		}
	}
}

// A real browser run found the chat page throwing "SVG_PAPERCLIP is not defined" (the constant
// was used by the page and never declared). Every SVG_* the pages use must be declared.
func TestEveryPageSVGConstantIsDeclared(t *testing.T) {
	for _, f := range []string{"ui/index.html", "ui/chat2.html"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		for _, m := range regexp.MustCompile(`SVG_[A-Z_]+`).FindAllString(s, -1) {
			if !regexp.MustCompile(`(const|let|var)\s+` + m + `\b`).MatchString(s) {
				t.Errorf("%s uses %s but never declares it", f, m)
			}
		}
	}
}

// An empty plan comes back from the API as null; the plan page must not throw on it (found in a real browser).
func TestPlanPageSurvivesAnEmptyPlan(t *testing.T) {
	b := []byte(readRepoText(t, "ui", "index.html"))
	if !strings.Contains(string(b), "if(!Array.isArray(r))r=[]") || strings.Contains(string(b), "const r=await api('/api/ledger?project=") {
		t.Fatal("ledger() must accept a null answer")
	}
}

// A real browser could not click the "change" buttons of the shortcuts table: the card was too narrow and
// the table overflowed under the next card. The card now takes its own row.
func TestShortcutsCardTakesItsOwnRow(t *testing.T) {
	b := []byte(readRepoText(t, "ui", "index.html"))
	if !strings.Contains(string(b), `id="shc" style="flex:1 1 100%"`) {
		t.Fatal("the shortcuts card must take the whole row")
	}
}
