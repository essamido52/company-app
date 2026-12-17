package app

// Order items 1-3 after group 5: phone-sized /chat page, satisfaction rating,
// usage chart by provider.

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestChat2MenuRuleComesBeforeTheMobileMedia(t *testing.T) {
	s := string(chat2HTML)
	a := strings.Index(s, "#menu{display:none")
	b := strings.Index(s, "@media(max-width:760px){#side")
	if a < 0 || b < 0 || a > b {
		t.Fatalf("the base #menu rule must come before the phone media rule or the menu button never shows (a=%d b=%d)", a, b)
	}
}

func TestRatingsRoundTrip(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	code, _ := a63Call(t, g, (*Gateway).registerRatings, "POST", "/api/ratings/add", `{"stars":0}`)
	if code != 400 {
		t.Fatalf("0 stars is a 400: %d", code)
	}
	code, _ = a63Call(t, g, (*Gateway).registerRatings, "POST", "/api/ratings/add", `{"stars":6}`)
	if code != 400 {
		t.Fatalf("6 stars is a 400: %d", code)
	}
	a63Call(t, g, (*Gateway).registerRatings, "POST", "/api/ratings/add", `{"stars":5,"note":"ممتاز"}`)
	code, out := a63Call(t, g, (*Gateway).registerRatings, "POST", "/api/ratings/add", `{"stars":3}`)
	if code != 200 {
		t.Fatal(code, out)
	}
	_, out = a63Call(t, g, (*Gateway).registerRatings, "GET", "/api/ratings", "")
	sm, _ := out["summary"].(map[string]any)
	if sm["count"] != float64(2) || sm["average"] != float64(4) {
		t.Fatalf("two ratings, average 4: %v", sm)
	}
}

func TestRatingAndUsageChartUIWiring(t *testing.T) {
	s := uiIndex(t)
	uiWant(t, s, "rateAdd(", "/api/ratings/add", "قيّم شغل الشركة", "d.providers", "const pal=[")
}

func TestParseIdeaLines(t *testing.T) {
	got := parseIdeaLines("1. **تطبيق وصفات** بسيط\n- مدير مصاريف للبيت\n٢\nx\n\n• قارئ مقالات بدون إنترنت")
	if len(got) != 3 || got[0] != "تطبيق وصفات بسيط" || got[2] != "قارئ مقالات بدون إنترنت" {
		t.Fatalf("clean one-line ideas only: %q", got)
	}
}

func TestIdeaGenUsesOneCallAndSavesNothing(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	old := ideaGenLLM
	ideaGenLLM = func(ctx context.Context, g *Gateway, prompt string) (string, error) {
		calls++
		if !strings.Contains(prompt, "مجانية") || !strings.Contains(prompt, "ألعاب") {
			t.Errorf("the prompt must ask for free tools and carry the topic: %s", prompt)
		}
		return "1. لعبة ذاكرة\n2. عدّاد عادات", nil
	}
	defer func() { ideaGenLLM = old }()
	code, out := a63Call(t, g, (*Gateway).registerIdeaGen, "POST", "/api/ideas/generate", `{"topic":"ألعاب"}`)
	if code != 200 || calls != 1 {
		t.Fatalf("one click, one call: code=%d calls=%d %v", code, calls, out)
	}
	if ideas, _ := out["ideas"].([]any); len(ideas) != 2 {
		t.Fatalf("ideas: %v", out)
	}
	if len(g.scLoadIdeas()) != 0 {
		t.Fatal("generating must not save anything to the idea box")
	}
	ideaGenLLM = func(ctx context.Context, g *Gateway, prompt string) (string, error) {
		return "", errors.New("no model")
	}
	code, _ = a63Call(t, g, (*Gateway).registerIdeaGen, "POST", "/api/ideas/generate", `{}`)
	if code != 502 {
		t.Fatalf("a model failure is a 502: %d", code)
	}
}

func TestSimpleModeIsOffByDefaultAndPersists(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if g.simpleModeOn() {
		t.Fatal("off by default")
	}
	code, out := a63Call(t, g, (*Gateway).registerSimpleMode, "POST", "/api/simple-mode", `{"on":true}`)
	if code != 200 || out["on"] != true || !g.simpleModeOn() {
		t.Fatalf("turning it on must persist: %d %v", code, out)
	}
	a63Call(t, g, (*Gateway).registerSimpleMode, "POST", "/api/simple-mode", `{"on":false}`)
	if g.simpleModeOn() {
		t.Fatal("turning it off must persist")
	}
}

func TestIdeaGenAndSimpleModeUIWiring(t *testing.T) {
	uiWant(t, uiIndex(t), "ideaGen()", "/api/ideas/generate", "ولّدلي أفكار", "simpleSet(", "/api/simple-mode", "وضع الشرح المبسّط")
	b, err := os.ReadFile("company.go")
	if err != nil || !strings.Contains(string(b), "simpleModeSystem") {
		t.Fatal("the chat send path must apply the simple-mode instruction")
	}
}

func TestQuickAskBoxWiring(t *testing.T) {
	uiWant(t, uiIndex(t), "function qaOpen(", "/api/quick-ask", "quick=1", "سؤال سريع")
}

func TestAlwaysOnTopIsHonestOffWindows(t *testing.T) {
	uiWant(t, uiIndex(t), "aotSet(", "النافذة فوق كل النوافذ")
	if windowTopmostSupported {
		t.Skip("ENV-SKIP: windows: needs a real window")
	}
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	code, _ := a63Call(t, g, func(g *Gateway, m *http.ServeMux) { g.regAPI(m, "/api/uiprefs", g.handleUIPrefs) }, "POST", "/api/uiprefs", `{"always_on_top":true}`)
	if code != 400 {
		t.Fatalf("where it cannot work it must say so: %d", code)
	}
	if g.scLoadUIPrefs().AlwaysOnTop {
		t.Fatal("a refused request must not be saved as on")
	}
}
