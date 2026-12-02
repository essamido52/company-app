package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestResetDur(t *testing.T) {
	if d := resetDur(`[403]: HTTP 403 (reset after 50s)`); d.Minutes() != 1 {
		t.Fatal(d)
	}
	if d := resetDur(`HTTP 403 (reset after 1m 9s)`); d.Seconds() != 69 {
		t.Fatal(d)
	}
	if d := resetDur("404 page not found"); d != 0 {
		t.Fatal(d)
	}
	if d := resetDur(`(reset after 9000m)`); d != 6*60*60*1e9 {
		t.Fatal(d)
	}
}

// Regression for Mo's probe report: over the known 9Router model list, the probe must
// return the FULL working set (ok + at-limit), and a POST while a probe is already
// running must answer with the live state so the button always shows the check.
var known9RouterModels = []string{
	"gc/gemini-3.1-pro-preview", "gc/gemini-3-pro-preview", "gc/gemini-3-flash-preview",
	"gc/gemini-3.1-flash-lite-preview", "gc/gemini-2.5-pro", "gc/gemini-2.5-flash",
	"gemini/gemini-4-hydrogen", "gemini/gemini-4-argon", "gemini/gemini-3.8-flash",
	"gemini/gemma-4-31b-it", "nvidia/nemotron-3.5-lightning-30b-a3b",
	"nvidia/nemotron-3-nano-omni-30b-a3b-reasoning", "nvidia/nemotron-3-ultra-550b-a55b",
	"nvidia/meta/llama-3.3-70b-instruct", "nvidia/minimaxai/minimax-m2.7",
	"nvidia/z-ai/glm-5.2", "nvidia/deepseek-ai/deepseek-v4-pro",
	"nvidia/moonshotai/kimi-k2.6", "kimchi/minimax-m3", "kimchi/kimi-k3",
	"kimchi/kimi-k3.1-pro", "kimchi/gemma-4-31b", "kimchi/deepseek-v4.1-flash",
	"kimchi/glm-5.3", "kimchi/deepseek-v4.1-flash-1017", "kimchi/glm-5.3-flash",
	"oc/deepseek-v4.1-flash-free", "oc/iceman-free", "oc/mimo-v2.6-flash-free",
	"oc/grok-4.7-free", "oc/qwen3-coder-free", "oc/glm-5.2-free",
	"dead/model-a", "dead/model-b", "dead/model-c", "dead/model-d", "dead/model-e",
	"dead/model-f", "dead/model-g", "dead/model-h",
}

func TestProbeFindsFullWorkingSet(t *testing.T) {
	limited := map[string]bool{"gc/gemini-2.5-flash": true, "kimchi/glm-5.3": true, "oc/grok-4.7-free": true, "oc/glm-5.2-free": true}
	want := map[string]bool{}
	for _, m := range known9RouterModels {
		if !strings.HasPrefix(m, "dead/") {
			want[m] = true
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &m)
		model, _ := m["model"].(string)
		switch {
		case limited[model]:
			w.WriteHeader(429)
			io.WriteString(w, `{"error":"rate limited, reset after 1m 9s"}`)
		case strings.HasPrefix(model, "dead/"):
			w.WriteHeader(404)
			io.WriteString(w, `{"error":"model not found"}`)
		default:
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"choices":[{"message":{"content":"تمام"}}]}`)
		}
	}))
	defer srv.Close()

	g := testGW(t)
	g.Providers = []Provider{{ID: "custom", Name: "9Router", BaseURL: "{base_url}", Enabled: true, FreeFilter: "all"}}
	g.Accounts = []Account{{ID: "a1", Provider: "custom", Label: "9Router", Key: "k", Enabled: true, Extra: map[string]string{"base_url": srv.URL}}}
	g.Models = map[string][]string{"custom": known9RouterModels}

	ps := &probeState{}
	g.ProbeAll(ps)

	ps.mu.Lock()
	defer ps.mu.Unlock()
	if len(ps.Working) != len(want) {
		t.Fatalf("working = %d, want the full %d: %v", len(ps.Working), len(want), ps.Working)
	}
	for _, m := range ps.Working {
		if !want[m] {
			t.Fatalf("unexpected working model %q", m)
		}
	}
	if ps.OK+ps.Limited != len(want) || ps.Failed != 8 {
		t.Fatalf("ok=%d limited=%d failed=%d", ps.OK, ps.Limited, ps.Failed)
	}
	if ps.Running {
		t.Fatal("probe must end not running")
	}
	// at-limit models are cooled exactly until their reset, dead ones for 6-24h
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cool["model:a1|gc/gemini-2.5-flash"].Before(g.now().Add(60 * time.Second)) {
		t.Fatal("limited model must be cooled until its reset")
	}
	if g.cool["model:a1|dead/model-a"].Before(g.now().Add(5 * time.Hour)) {
		t.Fatal("dead model must be cooled for hours")
	}
	if _, cooled := g.cool["model:a1|gc/gemini-2.5-pro"]; cooled {
		t.Fatal("a working model must never stay cooled")
	}
}

func TestProbePostWhileRunningShowsState(t *testing.T) {
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerProbe(mux)
	g.probe.mu.Lock()
	g.probe.Running, g.probe.Total, g.probe.Done = true, 40, 6
	g.probe.mu.Unlock()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/models/probe", nil))
	if rec.Code != 200 {
		t.Fatalf("pressing during a probe must show the check, got %d: %s", rec.Code, rec.Body)
	}
	var r struct {
		Running bool `json:"running"`
		Done    int  `json:"done"`
	}
	if json.Unmarshal(rec.Body.Bytes(), &r) != nil || !r.Running || r.Done != 6 {
		t.Fatalf("state not returned: %s", rec.Body)
	}
}
