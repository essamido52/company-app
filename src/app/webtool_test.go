package app

import (
	"context"
	"strings"
	"testing"
)

func TestStreamCWebSearchOffByDefault(t *testing.T) {
	g := testGW(t)
	fake := &scFakeDoer{}
	g.client = fake
	cfg := g.scWebCfg()
	if cfg.Enabled {
		t.Fatal("web search must be off by default")
	}
	ans := scWebSearch(context.Background(), g, "golang", cfg)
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

func TestStreamCWebSearchParsesAndCaches(t *testing.T) {
	g := testGW(t)
	fake := &scFakeDoer{body: `{"query":{"search":[{"title":"Go (لغة برمجة)","snippet":"<span class=\"s\">لغة</span> <b>Go</b> سريعة"}]}}`}
	g.client = fake
	cfg := scWebConfig{Enabled: true, Endpoint: scWebDefaultEndpoint, MaxResults: 3}
	a1 := scWebSearch(context.Background(), g, "Go", cfg)
	if !a1.OK || len(a1.Results) != 1 {
		t.Fatalf("first answer: %+v", a1)
	}
	if strings.ContainsAny(a1.Results[0].Snippet, "<>") {
		t.Fatalf("snippet still has html: %q", a1.Results[0].Snippet)
	}
	if !strings.Contains(a1.Results[0].URL, "ar.wikipedia.org/wiki/") {
		t.Fatalf("url = %q", a1.Results[0].URL)
	}
	a2 := scWebSearch(context.Background(), g, "go", cfg)
	if !a2.Cached {
		t.Fatalf("second answer should come from the cache: %+v", a2)
	}
	if fake.calls != 1 {
		t.Fatalf("network calls = %d, want 1", fake.calls)
	}
	if a2.At == "" {
		t.Fatal("cached answer must keep the date it was fetched")
	}
}

func TestStreamCWebSearchSettingsHandler(t *testing.T) {
	g := testGW(t)
	code, out := scGet(t, g, "/api/websearch/settings")
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	if out["enabled"] != false {
		t.Fatalf("default enabled = %v", out["enabled"])
	}
	code, out = scPost(t, g, "/api/websearch/settings", map[string]any{"enabled": true, "endpoint": scWebDefaultEndpoint, "max_results": 4})
	if code != 200 || out["enabled"] != true {
		t.Fatalf("enable: %d %v", code, out)
	}
	if !g.scWebCfg().Enabled {
		t.Fatal("setting not saved")
	}
}
