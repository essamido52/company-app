package app

// More findings from the red-team run: the benchmark firing on its own, and the
// budget that could be skipped by leaving the project name out.

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// 3. Nothing starts the benchmark by itself: adding an account probes read-only,
// and the benchmark only runs from the owner's own POST /api/bench.
func TestBenchmarkNeverStartsByItself(t *testing.T) {
	src, err := os.ReadFile("autosetup.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(src)
	// the only mention allowed is the function's own name in its definition and comment
	if n := strings.Count(body, "maybeBench()"); n > 0 {
		for _, line := range strings.Split(body, "\n") {
			if strings.Contains(line, "maybeBench()") && !strings.HasPrefix(strings.TrimSpace(line), "func ") {
				t.Fatalf("something still starts the benchmark on its own: %s", strings.TrimSpace(line))
			}
		}
	}
	if strings.Contains(body, "go g.BenchAll") {
		t.Fatal("the automatic setup must not start a benchmark")
	}
}

// 4. The budget cannot be dodged: no X-Project means the default project, and a
// project name with no rule of its own falls under the default rule.
func TestQuotaAppliesWithoutProjectHeader(t *testing.T) {
	g, base := quotaGW(t, 0)
	if _, out := qpost(t, base, "/api/quota/set", map[string]any{"project": "default", "max_requests": 1}); out["error"] != nil {
		t.Fatalf("set failed: %v", out["error"])
	}
	// no header at all
	if rec := proxyAs(t, g, ""); rec.Code != 200 {
		t.Fatalf("first request must pass: %d %s", rec.Code, rec.Body.String())
	}
	rec := proxyAs(t, g, "")
	if rec.Code != 429 {
		t.Fatalf("the default budget must stop a request with no project header: %d %s", rec.Code, rec.Body.String())
	}
	// an invented project name must not open a hole
	rec = proxyAs(t, g, "somethingelse")
	if rec.Code != 429 {
		t.Fatalf("an unknown project must fall under the default budget: %d %s", rec.Code, rec.Body.String())
	}
}

// 4b. Embeddings go through the same budget.
func TestEmbeddingsRespectQuota(t *testing.T) {
	g := testGW(t)
	setup(g,
		[]Provider{{ID: "custom", Name: "custom", Enabled: true, LimitScope: "model"}},
		[]Account{{ID: "a1", Provider: "custom", Enabled: true, Key: "k"}},
		map[string][]string{"custom": {"alpha"}},
	)
	mux := http.NewServeMux()
	g.registerQuota(mux)
	g.registerEmbeddings(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	qpost(t, srv.URL, "/api/quota/set", map[string]any{"project": "default", "max_requests": 1})
	body := `{"model":"x","input":"hi"}`
	for i, want := range []int{503, 429} { // first goes out (and finds no provider), second is refused
		resp, err := http.Post(srv.URL+"/v1/embeddings", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("embedding request %d: got %d want %d", i, resp.StatusCode, want)
		}
	}
}
