package app

import (
	"errors"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestGuessProviderFromKeyShape(t *testing.T) {
	for k, want := range map[string]string{
		"sk-or-v1-abcdef123456": "openrouter", "gsk_abcdefgh12345": "groq", "nvapi-abcdefgh1234": "nvidia",
		"AIzaSyAbcdefgh1234": "google", "csk-abcdefgh1234": "cerebras", "hf_abcdefgh1234": "huggingface",
		"  gsk_abcdefgh12345  ": "groq",
	} {
		if id, _ := guessProviderFromKey(k); id != want {
			t.Errorf("%q -> %q, want %q", k, id, want)
		}
	}
	for _, k := range []string{"", "gsk_", "sk-or-v1-", "abcdefghijklmnop", "xYz123456789abcdef"} {
		if id, _ := guessProviderFromKey(k); id != "" {
			t.Errorf("%q must not be guessed, got %q", k, id)
		}
	}
}

func TestGuessRouteNeverEchoesOrStoresTheKey(t *testing.T) {
	g := testGW(t)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, localReq("POST", "http://127.0.0.1/api/account/guess-provider", strings.NewReader(`{"key":"gsk_SECRETSECRET123456"}`)))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"provider":"groq"`) || !strings.Contains(w.Body.String(), "تخمين") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "SECRETSECRET") {
		t.Fatal("the key must never be echoed")
	}
	if len(g.Accounts) != 0 {
		t.Fatal("a guess adds no account")
	}
}

func TestOpenProjectFolderIsOwnerGatedAndConfinedToTheProject(t *testing.T) {
	g := testGW(t)
	g.Mem = openTestStore(t, g.P.Root)
	os.MkdirAll(g.projectPath("p1"), 0o755)
	var opened []string
	old := openFolderFn
	openFolderFn = func(d string) error { opened = append(opened, d); return nil }
	t.Cleanup(func() { openFolderFn = old })
	post := func(body string, owner bool) *httptest.ResponseRecorder {
		r := localReq("POST", "http://127.0.0.1/api/project/open-folder", strings.NewReader(body))
		if owner {
			r.Header.Set("X-Owner-Token", g.ownerToken)
		}
		w := httptest.NewRecorder()
		g.Handler().ServeHTTP(w, r)
		return w
	}
	if w := post(`{"project":"p1"}`, false); w.Code != 403 || len(opened) != 0 {
		t.Fatalf("without the page's token nothing opens: %d", w.Code)
	}
	if w := post(`{"project":"../etc"}`, true); w.Code != 400 || len(opened) != 0 {
		t.Fatalf("a path escape is refused: %d", w.Code)
	}
	if w := post(`{"project":"nope"}`, true); w.Code != 404 {
		t.Fatalf("unknown project: %d", w.Code)
	}
	if w := post(`{"project":"p1"}`, true); w.Code != 200 || len(opened) != 1 || opened[0] != g.projectPath("p1") {
		t.Fatalf("opens exactly the project folder: %d %v", w.Code, opened)
	}
	openFolderFn = func(string) error { return errors.New("no opener") }
	if w := post(`{"project":"p1"}`, true); w.Code != 501 || !strings.Contains(w.Body.String(), "المسار") {
		t.Fatalf("an honest error with the path: %d %s", w.Code, w.Body.String())
	}
}

func TestSection8PageWiring(t *testing.T) {
	uiWant(t, uiIndex(t), "retryClar(", "حاول تاني بتوضيح", "/api/account/guess-provider", "/api/project/open-folder", "openFolderP()")
}
