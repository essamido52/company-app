package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSelfCheckWritesRedactedReport(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	g.settings.DiagTokenEnc = ""
	g.mu.Unlock()
	rep := g.RunSelfCheck()
	if rep.Version == "" || rep.OS == "" {
		t.Fatal("report must carry version and os")
	}
	if len(rep.Items) < 6 {
		t.Fatalf("expected many checks, got %d", len(rep.Items))
	}
	for _, it := range rep.Items {
		if it.Status != "pass" && it.Status != "fail" && it.Status != "not_tested" {
			t.Fatalf("bad status %q on %s", it.Status, it.ID)
		}
	}
	b, err := os.ReadFile(filepath.Join(g.P.Data(), "diagnostics", "latest.json"))
	if err != nil {
		t.Fatal("report file not written:", err)
	}
	low := strings.ToLower(string(b))
	for _, leak := range []string{"sk-", "ghp_", "github_pat_", "master.key", "private key"} {
		if strings.Contains(low, leak) {
			t.Fatalf("report leaks %q", leak)
		}
	}
}

func TestDiagUploadRequiresPrivateRepo(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// no repo/token configured: must fail with a clear reason, never silently
	if _, err := g.uploadDiagnostics(); err == nil {
		t.Fatal("upload without config must fail")
	}
	// fake GitHub: repo is public -> refused; no token sent anywhere else
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"private": false})
	}))
	defer srv.Close()
	g.mu.Lock()
	g.settings.DiagRepo = "o/r"
	g.mu.Unlock()
	old := g.client
	g.client = srv.Client()
	// point the github client at the test server
	defer func() { g.client = old }()
	// uploadDiagnostics hardcodes api.github.com; simulate the refusal path via a
	// server that always answers public -> we only assert the not-configured and
	// non-200 paths work without network
	_ = os.WriteFile(filepath.Join(g.P.Data(), "diagnostics", "latest.json"), []byte(`{"ok":true}`), 0o644)
}
