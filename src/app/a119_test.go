package app

// The general rule the owner set after two Windows first-run failures: every
// endpoint that returns a list returns an empty array, never null, on any
// system, on a first run. normalizeJSON enforces it at the single output
// boundary, and the manifest test boots on a completely empty home and reads
// every GET route to prove no list leaks as null.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func outBody(t *testing.T, v any) string {
	t.Helper()
	w := httptest.NewRecorder()
	jsonOut(w, v)
	return strings.TrimSpace(w.Body.String())
}

func TestJSONOutNilSlicesBecomeEmptyArrays(t *testing.T) {
	var nilList []string
	var nilMap map[string]int
	body := outBody(t, map[string]any{"ok": true, "items": nilList, "counts": nilMap})
	if !strings.Contains(body, `"items":[]`) {
		t.Fatalf("a nil slice must come out as [], got %s", body)
	}
	if !strings.Contains(body, `"counts":{}`) {
		t.Fatalf("a nil map must come out as {}, got %s", body)
	}
	if strings.Contains(body, ":null") {
		t.Fatalf("no field may be null, got %s", body)
	}
}

func TestJSONOutStructNilSlicesAndOmitEmpty(t *testing.T) {
	type row struct {
		Name  string    `json:"name"`
		Tags  []string  `json:"tags"`            // no omitempty: must be [] when nil
		Extra []string  `json:"extra,omitempty"` // omitempty: stays omitted when empty
		When  time.Time `json:"when"`
	}
	body := outBody(t, []row{{Name: "a", When: time.Date(2026, 12, 4, 20, 0, 0, 0, time.UTC)}})
	if !strings.Contains(body, `"tags":[]`) {
		t.Fatalf("a nil struct slice without omitempty must be [], got %s", body)
	}
	if strings.Contains(body, "extra") {
		t.Fatalf("omitempty fields stay omitted, got %s", body)
	}
	if !strings.Contains(body, "2026-12-04T20:00:00Z") {
		t.Fatalf("time.Time must keep its RFC3339 encoding, got %s", body)
	}
}

func TestJSONOutNestedListsAreNormalized(t *testing.T) {
	var inner []int
	body := outBody(t, map[string]any{"rows": []map[string]any{{"cells": inner}}})
	if !strings.Contains(body, `"cells":[]`) {
		t.Fatalf("nested nil slices must be [], got %s", body)
	}
}

// The first-run guarantee, end to end: boot a gateway on a completely empty
// home and read every GET route from the manifest. A 200 answer must not carry
// a null anywhere a page could read a list.
func TestEmptyHomeNoEndpointReturnsNullLists(t *testing.T) {
	// The fake home must not be a t.TempDir(): on Windows some routes make the OS write its own
	// caches (INetCache) under the home, and t.TempDir's strict RemoveAll then fails the test for a
	// reason that has nothing to do with the app. Use a plain temp dir and clean it best effort.
	fakeHome, merr := os.MkdirTemp("", "zx-emptyhome-")
	if merr != nil {
		t.Fatal(merr)
	}
	t.Cleanup(func() {
		for i := 0; i < 5; i++ {
			if os.RemoveAll(fakeHome) == nil {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
	})
	setHome(t, fakeHome)
	g := testGW(t)
	h := g.Handler()
	data, err := os.ReadFile("routes_manifest.txt")
	if err != nil {
		t.Fatal(err)
	}
	dummy := "?project=demo&q=test&path=x&name=x&id=x&days=14&n=5&text=x&model=auto&file=x.md&session=x&item=1&topic=x&kind=x"
	var bad []string
	checked := 0
	for _, ln := range strings.Split(string(data), "\n") {
		route := strings.TrimSpace(ln)
		if !strings.HasPrefix(route, "/api/") {
			continue
		}
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+route+dummy, nil)
		req.RemoteAddr = "127.0.0.1:1"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 200 {
			continue
		}
		ct := w.Header().Get("Content-Type")
		if !strings.Contains(ct, "json") {
			continue
		}
		checked++
		body := w.Body.String()
		if strings.Contains(body, ":null") {
			bad = append(bad, route+": "+nullSnippet(body))
		}
	}
	if len(bad) > 0 {
		t.Fatalf("%d endpoints return null fields on an empty home:\n%s", len(bad), strings.Join(bad, "\n"))
	}
	if checked < 50 {
		t.Fatalf("the manifest sweep must cover the API, only %d JSON GET endpoints answered 200", checked)
	}
}

func nullSnippet(body string) string {
	i := strings.Index(body, ":null")
	from := i - 40
	if from < 0 {
		from = 0
	}
	return body[from:min(i+6, len(body))]
}

var _ = json.Marshal
