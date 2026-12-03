package app

// Tests for stream H4 web sources (بحث ويب مع مصادر). The network is faked
// with scFakeDoer; the switch must stay off by default and no call may happen
// while it is off.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const h4WikiBody = `{"query":{"pages":{
"11":{"pageid":11,"ns":0,"title":"غو (لغة برمجة)","index":1,"extract":"غو لغة برمجة سريعة. طورتها جوجل سنة 2009.","fullurl":"https://ar.wikipedia.org/wiki/%D8%BA%D9%88_(%D9%84%D8%BA%D8%A9_%D8%A8%D8%B1%D9%85%D8%AC%D8%A9)"},
"22":{"pageid":22,"ns":0,"title":"بايثون","index":2,"extract":"بايثون لغة سهلة التعلم.","fullurl":"https://ar.wikipedia.org/wiki/%D8%A8%D8%A7%D9%8A%D8%AB%D9%88%D9%86"}
}}}`

func h4Cfg(on bool) scWebConfig {
	return scWebConfig{Enabled: on, Endpoint: scWebDefaultEndpoint, MaxResults: 3}
}

func TestH4WebSearchOffByDefault(t *testing.T) {
	g := testGW(t)
	fake := &scFakeDoer{}
	g.client = fake
	cfg := g.scWebCfg()
	if cfg.Enabled {
		t.Fatal("web sources must be off by default")
	}
	ans := h4WebSearch(context.Background(), g, "غو", cfg)
	if ans.OK {
		t.Fatalf("answer with the switch off: %+v", ans)
	}
	if fake.calls != 0 {
		t.Fatalf("made %d network calls while the switch was off", fake.calls)
	}
	if !strings.Contains(ans.Hint, "opt-in") {
		t.Fatalf("hint = %q", ans.Hint)
	}
}

func TestH4WebSearchNumberedSourcesAndCache(t *testing.T) {
	g := testGW(t)
	fake := &scFakeDoer{body: h4WikiBody}
	g.client = fake
	a1 := h4WebSearch(context.Background(), g, "غو", h4Cfg(true))
	if !a1.OK || len(a1.Sources) != 2 {
		t.Fatalf("first answer: %+v", a1)
	}
	if a1.Sources[0].Num != 1 || a1.Sources[0].Title != "غو (لغة برمجة)" {
		t.Fatalf("source 1: %+v", a1.Sources[0])
	}
	if !strings.Contains(a1.Sources[0].URL, "ar.wikipedia.org/wiki/") {
		t.Fatalf("url = %q", a1.Sources[0].URL)
	}
	// every summary sentence carries its source number
	for _, want := range []string{"[1]", "[2]"} {
		if !strings.Contains(a1.Summary, want) {
			t.Fatalf("summary missing %s: %q", want, a1.Summary)
		}
	}
	if !strings.Contains(a1.Summary, "سريعة. [1]") {
		t.Fatalf("sentence not tied to its source: %q", a1.Summary)
	}
	if a1.At == "" {
		t.Fatal("answer must carry the fetch date")
	}
	// cache: second call serves from data/webcache.jsonl, no new network call
	a2 := h4WebSearch(context.Background(), g, "  غو  ", h4Cfg(true))
	if !a2.Cached {
		t.Fatalf("second answer should come from the cache: %+v", a2)
	}
	if fake.calls != 1 {
		t.Fatalf("network calls = %d, want 1", fake.calls)
	}
	content := scRead(t, h4WebCachePath(g))
	lines := strings.Split(strings.TrimSpace(content), "\n")
	if len(lines) != 1 {
		t.Fatalf("cache lines = %d, want 1", len(lines))
	}
	if !strings.Contains(lines[0], `"at"`) || !strings.Contains(lines[0], "غو") {
		t.Fatalf("cache line must carry the query and its date: %s", lines[0])
	}
}

func TestH4WebSearchNoNetworkHint(t *testing.T) {
	g := testGW(t)
	fake := &scFakeDoer{err: errors.New("dial tcp: no route")}
	g.client = fake
	ans := h4WebSearch(context.Background(), g, "غو", h4Cfg(true))
	if ans.OK {
		t.Fatalf("should not be ok: %+v", ans)
	}
	if !strings.Contains(ans.Hint, "مفيش نت") {
		t.Fatalf("hint = %q", ans.Hint)
	}
	if strings.Contains(ans.Hint, "dial tcp") {
		t.Fatalf("hint should be neutral, not a raw error dump: %q", ans.Hint)
	}
}

func TestH4WebSearchHandlers(t *testing.T) {
	g := testGW(t)
	fake := &scFakeDoer{body: h4WikiBody}
	g.client = fake

	// status with the default switch: off, with a neutral hint
	w := httptest.NewRecorder()
	h4Mux(g).ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1/api/websearch/status", nil))
	if w.Code != 200 {
		t.Fatalf("status code = %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"enabled":false`) || !strings.Contains(w.Body.String(), "opt-in") {
		t.Fatalf("status body = %s", w.Body.String())
	}

	// GET without q is a neutral hint, never a red error
	w = httptest.NewRecorder()
	h4Mux(g).ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1/api/websearch", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"hint"`) {
		t.Fatalf("empty query body = %s", w.Body.String())
	}

	// enable the switch through stream C's settings file, then search
	if err := writeJSON(scWebConfigPath(g), h4Cfg(true)); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	h4Mux(g).ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1/api/websearch?q=%D8%BA%D9%88", nil))
	if w.Code != 200 {
		t.Fatalf("search code = %d", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, `"ok":true`) || !strings.Contains(body, "[1]") {
		t.Fatalf("search body = %s", body)
	}
	if fake.calls != 1 {
		t.Fatalf("network calls = %d, want 1", fake.calls)
	}
}

// TestH4MuxCoexistsWithStreamC proves the method-scoped GET pattern mounts on
// the same mux as stream C's wider /api/websearch pattern without a panic, so
// the merger can add g.registerH4(mux) next to g.registerStreamC(mux) safely.
func TestH4MuxCoexistsWithStreamC(t *testing.T) {
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerStreamC(mux)
	g.registerH4(mux)
	// a GET with q= routes to the upgraded handler; POST still reaches stream C
	fake := &scFakeDoer{body: h4WikiBody}
	g.client = fake
	if err := writeJSON(scWebConfigPath(g), h4Cfg(true)); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1/api/websearch?q=%D8%BA%D9%88", nil))
	if !strings.Contains(w.Body.String(), `"sources"`) {
		t.Fatalf("GET should serve the upgraded handler: %s", w.Body.String())
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "http://127.0.0.1/api/websearch", strings.NewReader(`{"query":"غو"}`)))
	if w.Code != 200 {
		t.Fatalf("stream C POST = %d", w.Code)
	}
}
