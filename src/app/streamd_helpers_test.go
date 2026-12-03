package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sdTestGW(t *testing.T) *Gateway {
	t.Helper()
	root := t.TempDir()
	g := &Gateway{P: Paths{Root: root}, Models: map[string][]string{}, DesignModels: map[string][]string{}, cool: map[string]time.Time{}, strikes: map[string]int{}, acc: map[string]*accState{}, usage: map[string]int{}, paidBlocked: map[string]bool{}, dropped: map[string]bool{}}
	g.settings = defaultSettings()
	return g
}

func sdMux(g *Gateway) *http.ServeMux {
	m := http.NewServeMux()
	g.registerStreamD(m)
	return m
}

func sdDo(t *testing.T, m *http.ServeMux, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rd)
	rec := httptest.NewRecorder()
	m.ServeHTTP(rec, req)
	out := map[string]any{}
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func sdWriteFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func sdNewProject(t *testing.T, g *Gateway, name string) string {
	dir := filepath.Join(g.P.Root, "projects", name)
	os.MkdirAll(dir, 0o755)
	return dir
}

// fake LLM: echoes the model and last user content, records calls.
type sdFake struct {
	calls []string
	fail  string
}

func (f *sdFake) llm(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
	f.calls = append(f.calls, model)
	if f.fail == model {
		return "", "", errors.New("boom")
	}
	last := msgs[len(msgs)-1].Content
	return "reply(" + model + "):" + sdClip(last, 30), model + "-used", nil
}

func sdContains(t *testing.T, s string, subs ...string) {
	t.Helper()
	for _, x := range subs {
		if !strings.Contains(s, x) {
			t.Fatalf("expected %q in %q", x, s)
		}
	}
}

func TestStreamD_AllRoutes_NoServerError(t *testing.T) {
	g := sdTestGW(t)
	g.Providers = []Provider{{ID: "p1", Name: "Prov One", Enabled: true}}
	m := sdMux(g)
	// every route, GET: must never be a 5xx and never a panic; POST-only ones answer 405.
	n := 0
	for _, p := range g.apiRoutes {
		rec := httptest.NewRecorder()
		m.ServeHTTP(rec, httptest.NewRequest("GET", p, nil))
		if rec.Code >= 500 {
			t.Fatalf("%s -> %d", p, rec.Code)
		}
		n++
	}
	if n < 35 {
		t.Fatalf("only %d routes registered", n)
	}
}

// os_MkdirKey makes the data dir so saveAccounts can create its master key.
func os_MkdirKey(t *testing.T, g *Gateway) error {
	return os.MkdirAll(g.P.Data(), 0o755)
}
