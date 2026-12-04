package app

// Windows CI (z14) found the settings "احفظ" (webhook) button showing no visible
// effect there while passing on Linux. These tests pin the server half of that
// button: the save must work when the config file already exists (the classic
// Windows rename-over-existing difference), and the finish ping must really
// POST once with only project, event and time.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func whMux(t *testing.T) (*Gateway, *http.ServeMux) {
	t.Helper()
	setHome(t, t.TempDir())
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerWebhookDone(mux)
	return g, mux
}

func whPost(t *testing.T, mux *http.ServeMux, u string) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"url": u})
	r := httptest.NewRequest(http.MethodPost, "/api/webhook/done", bytes.NewReader(b))
	r.Header.Set("X-Zaynox-UI", "1")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func whGetURL(t *testing.T, mux *http.ServeMux) string {
	t.Helper()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/webhook/done", nil))
	var out struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.URL
}

// Saving a second time must overwrite the first: on Windows a naive
// temp-file-plus-rename fails when the target already exists, which would make
// every save after the first silently lose the new value.
func TestWebhookDoneSaveTwiceOverwrites(t *testing.T) {
	_, mux := whMux(t)
	if w := whPost(t, mux, "https://example.com/one"); w.Code != 200 {
		t.Fatalf("first save: code %d body %s", w.Code, w.Body)
	}
	if got := whGetURL(t, mux); got != "https://example.com/one" {
		t.Fatalf("after first save got %q", got)
	}
	if w := whPost(t, mux, "https://example.com/two"); w.Code != 200 {
		t.Fatalf("second save (overwrite): code %d body %s", w.Code, w.Body)
	}
	if got := whGetURL(t, mux); got != "https://example.com/two" {
		t.Fatalf("overwrite lost the new value, got %q", got)
	}
}

// The same guarantee on the primitive itself: writeJSON over an existing file.
func TestWriteJSONOverwritesExisting(t *testing.T) {
	p := filepath.Join(t.TempDir(), "cfg.json")
	if err := writeJSON(p, map[string]string{"v": "1"}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(p, map[string]string{"v": "2"}); err != nil {
		t.Fatalf("overwrite failed: %v", err)
	}
	var out map[string]string
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &out); err != nil || out["v"] != "2" {
		t.Fatalf("overwrite content wrong: %s err=%v", b, err)
	}
	if _, err := os.Stat(p + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("the temp file must not be left behind")
	}
}

// The finish ping: exactly one POST with project, event and time. Nothing else.
func TestFireDoneWebhookPostsOnce(t *testing.T) {
	g, mux := whMux(t)
	_ = mux
	var hits int
	var payload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		json.NewDecoder(r.Body).Decode(&payload)
	}))
	defer srv.Close()
	if w := whPost(t, mux, srv.URL); w.Code != 200 {
		t.Fatalf("save: code %d", w.Code)
	}
	g.fireDoneWebhook("demo")
	if hits != 1 {
		t.Fatalf("expected exactly one POST, got %d", hits)
	}
	if payload["event"] != "done" || payload["project"] != "demo" || payload["ts"] == "" {
		t.Fatalf("payload must be project+event+time only, got %v", payload)
	}
	if len(payload) != 3 {
		t.Fatalf("the ping must carry nothing beyond project, event and ts, got %v", payload)
	}
}

// No URL configured means no call at all (opt-in).
func TestFireDoneWebhookWithoutURLStaysQuiet(t *testing.T) {
	g, _ := whMux(t)
	g.fireDoneWebhook("demo") // must not panic or block
}
