package app

// 47: the source check fetches each link the answer carries and says plainly whether it
// opens, with the page's own title. A dead link is reported as dead, never quietly kept.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSourceCheckFetchesEveryLinkAndReportsTheRealState(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.Write([]byte(`<html><head><title>صفحة شغالة · Example</title></head><body>hi</body></html>`))
		case "/dead":
			w.WriteHeader(404)
		default:
			w.WriteHeader(500)
		}
	}))
	defer up.Close()

	g := testGW(t)
	text := "الكلام ده من " + up.URL + "/ok وفيه كمان " + up.URL + "/dead و" + up.URL + "/ok."
	w := call(g, "/api/sources/check", map[string]any{"text": text})
	if w.Code != 200 {
		t.Fatalf("47: %d %s", w.Code, w.Body.String())
	}
	var out struct {
		Sources []srcCheck `json:"sources"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Sources) != 2 {
		t.Fatalf("47: the same link twice must be checked once, got %d: %+v", len(out.Sources), out.Sources)
	}
	live, dead := out.Sources[0], out.Sources[1]
	if !live.OK || live.Status != 200 || !strings.Contains(live.Title, "صفحة شغالة") {
		t.Fatalf("47: a live source must carry its real title, got %+v", live)
	}
	if dead.OK || dead.Status != 404 || dead.Error == "" {
		t.Fatalf("47: a dead source must be reported dead with a reason, got %+v", dead)
	}
}

func TestSourceCheckRefusesNothingAndCapsTheList(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	defer up.Close()
	g := testGW(t)
	var urls []string
	for i := 0; i < 12; i++ {
		urls = append(urls, up.URL+"/p"+itoa(i))
	}
	urls = append(urls, "file:///etc/passwd", "javascript:alert(1)")
	w := call(g, "/api/sources/check", map[string]any{"urls": urls})
	if w.Code != 200 {
		t.Fatalf("47: %d", w.Code)
	}
	var out struct {
		Sources []srcCheck `json:"sources"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Sources) != 8 {
		t.Fatalf("47: at most 8 links are checked per answer, got %d", len(out.Sources))
	}
	for _, s := range out.Sources {
		if !strings.HasPrefix(s.URL, "http://") && !strings.HasPrefix(s.URL, "https://") {
			t.Fatalf("47: only http and https are fetched, got %s", s.URL)
		}
	}
}
