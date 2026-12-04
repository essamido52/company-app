package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func drPostJSON(mux *http.ServeMux, path string, v any) *httptest.ResponseRecorder {
	return accPost(mux, path, v, "127.0.0.1:5555")
}

func drSetup(t *testing.T) (*Gateway, *http.ServeMux) {
	setHome(t, t.TempDir())
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerDesignRefs(mux)
	return g, mux
}

const drSample = `<div class="hero">
  <h1 class="title">Welcome to the product page</h1>
  <p class="lead">We build tools that people love to use</p>
  <button class="cta primary">Get started for free today</button>
  <section class="features grid three-columns">
  <article class="card shadow soft">First feature description goes here</article>
  <article class="card shadow soft">Second feature description goes here</article>
  <article class="card shadow soft">Third feature description goes here</article>
  </section>
  <footer class="footer dark">Copyright by the example company 2026</footer>
</div>
@keyframes fade-in-up { from { opacity: 0; transform: translateY(12px) } to { opacity: 1 } }
.hero { animation: fade-in-up 600ms ease-out both; }
`

func TestDesignRefAddNeedsALessonAndKeepsRetired(t *testing.T) {
	g, mux := drSetup(t)
	if w := drPostJSON(mux, "/api/designrefs/add", map[string]any{"name": "x"}); w.Code != 400 {
		t.Fatalf("a reference with no lesson must be refused, got %d", w.Code)
	}
	if w := drPostJSON(mux, "/api/designrefs/add", map[string]any{"name": "", "ideas": "a"}); w.Code != 400 {
		t.Fatalf("a nameless reference must be refused, got %d", w.Code)
	}
	w := drPostJSON(mux, "/api/designrefs/add", map[string]any{"name": "landing", "level": "polished", "sample": drSample})
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	id := g.drLoad().Refs[0].ID
	if w := drPostJSON(mux, "/api/designrefs/retire", map[string]any{"id": id}); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	st := g.drLoad()
	if len(st.Refs) != 1 || st.Refs[0].RetiredAt == "" || st.Refs[0].Sample == "" {
		t.Fatal("a retired reference must be kept with its date, not deleted")
	}
	if g.designContext() != "" {
		t.Fatal("a retired reference must not be shown to the builder")
	}
	if g.designCopyRefusal("a.html", drSample) != "" {
		t.Fatal("a retired reference must not block writes")
	}
	if w := drPostJSON(mux, "/api/designrefs/retire", map[string]any{"id": "nope"}); w.Code != 404 {
		t.Fatalf("unknown id must be 404, got %d", w.Code)
	}
}

func TestDesignRefBuilderSeesLessonsNeverTheSample(t *testing.T) {
	g, mux := drSetup(t)
	drPostJSON(mux, "/api/designrefs/add", map[string]any{"name": "landing", "level": "مستوى عالي", "motion": "حركة ناعمة", "animation": "fade-in-up", "ideas": "بطاقات بظل خفيف", "sample": drSample})
	c := g.designContext()
	for _, want := range []string{"landing", "مستوى عالي", "حركة ناعمة", "fade-in-up", "بطاقات بظل خفيف", "ممنوع"} {
		if !strings.Contains(c, want) {
			t.Fatalf("builder context misses %q: %s", want, c)
		}
	}
	if strings.Contains(c, "Welcome to the product page") || strings.Contains(c, "translateY") {
		t.Fatal("the sample itself must never reach the builder")
	}
	// the list endpoint also hides the sample
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/designrefs", nil))
	if strings.Contains(w.Body.String(), "Welcome to the product page") || !strings.Contains(w.Body.String(), `"has_sample":true`) {
		t.Fatal("list must say a sample exists without returning it: " + w.Body.String())
	}
	setHome(t, t.TempDir())
	if testGW(t).designContext() != "" {
		t.Fatal("no references means no extra prompt text")
	}
}

func TestDesignRefRefusesCopyButAllowsOwnDesign(t *testing.T) {
	g, mux := drSetup(t)
	drPostJSON(mux, "/api/designrefs/add", map[string]any{"name": "landing", "ideas": "x", "sample": drSample})
	// a pasted copy, with different indentation and case
	copyText := "<!-- mine -->\n" + strings.ToUpper(strings.ReplaceAll(drSample, "  ", "\t"))
	if g.designCopyRefusal("index.html", copyText) == "" {
		t.Fatal("a verbatim copy must be refused")
	}
	// the endpoint says the same thing
	w := drPostJSON(mux, "/api/designrefs/check", map[string]any{"path": "index.html", "content": copyText})
	if !strings.Contains(w.Body.String(), `"refused":true`) || !strings.Contains(w.Body.String(), "landing") {
		t.Fatal(w.Body.String())
	}
	// a design that uses the same ideas in its own words and markup
	own := `<main class="stage">
  <h1>Zaynox Studio</h1>
  <a class="go" href="/start">Start building</a>
</main>
.stage { animation: rise 500ms ease-out both; }
@keyframes rise { from { opacity: 0; transform: translateY(20px) } to { opacity: 1 } }
`
	if why := g.designCopyRefusal("index.html", own); why != "" {
		t.Fatal("an own design inspired by the reference must pass: " + why)
	}
	// a few shared lines are not a copy
	few := strings.Join(strings.Split(drSample, "\n")[:3], "\n") + "\n" + own
	if why := g.designCopyRefusal("index.html", few); why != "" {
		t.Fatal("three shared lines are not a copy: " + why)
	}
	// a long identical run is, even inside a bigger file
	big := own + strings.Join(strings.Split(drSample, "\n")[1:10], "\n")
	if g.designCopyRefusal("index.html", big) == "" {
		t.Fatal("a long identical run inside a bigger file must be refused")
	}
}

// the engine must really call both: the lessons into the prompt and the check before a write.
func TestDesignRefIsWiredIntoTheEngine(t *testing.T) {
	b, err := os.ReadFile("engine.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, "e.g.designContext()") || !strings.Contains(s, "e.g.designCopyRefusal(f.Path, f.Content)") {
		t.Fatal("engine.go does not use the design reference")
	}
	if strings.Index(s, "designCopyRefusal") > strings.Index(s, "os.WriteFile(full, []byte(f.Content)") {
		t.Fatal("the copy check must run before the file is written")
	}
}
