package app

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func h2Gateway(t *testing.T) (*Gateway, *http.ServeMux) {
	g := &Gateway{P: Paths{Root: t.TempDir()}}
	mux := http.NewServeMux()
	g.registerRoleperm(mux)
	g.registerAutoapprove(mux)
	return g, mux
}

func h2Do(mux *http.ServeMux, method, target, body string) string {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if method == "POST" && !strings.HasPrefix(body, "{") {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w.Body.String()
}

func TestRolepermGlob(t *testing.T) {
	cases := []struct {
		p, s string
		want bool
	}{
		{"**/*.go", "app/a.go", true},
		{"**/*.go", "a.go", true},
		{"**/*.go", "app/a.txt", false},
		{"docs/**", "docs/x/y.md", true},
		{"docs/*.md", "docs/x/y.md", false},
		{"src/**/test_*.go", "src/a/b/test_x.go", true},
	}
	for _, c := range cases {
		if rpGlob(c.p, c.s) != c.want {
			t.Errorf("glob %s vs %s want %v", c.p, c.s, c.want)
		}
	}
}

func TestRolepermCheck(t *testing.T) {
	f := RoleFile{Roles: map[string]RoleRule{
		"reviewer": {ReadOnly: true, AllowedGlobs: []string{"**/*.go"}},
		"editor":   {AllowedGlobs: []string{"app/**"}, MaxFiles: 3},
		"tester":   {AllowedCommands: []string{"go", "ls"}},
	}}
	// neutral with no config
	if d := RoleCheck(RoleFile{}, false, "editor", "write", "a.go", 0); !d.Allow || !d.Neutral {
		t.Fatal("no config should be neutral allow", d)
	}
	if d := RoleCheck(f, true, "builder", "write", "a.go", 0); !d.Allow || !d.Neutral {
		t.Fatal("unknown role should be neutral allow", d)
	}
	if d := RoleCheck(f, true, "reviewer", "write", "a.go", 0); d.Allow || !strings.Contains(d.Reason, "read-only") {
		t.Fatal("reviewer write must be denied", d)
	}
	if d := RoleCheck(f, true, "reviewer", "read", "x/a.go", 0); !d.Allow {
		t.Fatal(d)
	}
	if d := RoleCheck(f, true, "reviewer", "read", "x/a.txt", 0); d.Allow {
		t.Fatal(d)
	}
	if d := RoleCheck(f, true, "reviewer", "read", "../etc/passwd", 0); d.Allow {
		t.Fatal("traversal must be denied", d)
	}
	if d := RoleCheck(f, true, "editor", "write", "app/a.go", 3); !d.Allow {
		t.Fatal(d)
	}
	if d := RoleCheck(f, true, "editor", "write", "app/a.go", 4); d.Allow {
		t.Fatal("over max files", d)
	}
	if d := RoleCheck(f, true, "editor", "write", "cmd/a.go", 1); d.Allow {
		t.Fatal(d)
	}
	if d := RoleCheck(f, true, "tester", "run", "go test ./...", 0); !d.Allow {
		t.Fatal(d)
	}
	if d := RoleCheck(f, true, "tester", "run", "go test && rm -rf x", 0); d.Allow {
		t.Fatal("chained command must be denied", d)
	}
	if d := RoleCheck(f, true, "tester", "run", "go test $(whoami)", 0); d.Allow {
		t.Fatal("substitution must be denied", d)
	}
	if d := RoleCheck(f, true, "tester", "fly", "x", 0); d.Allow {
		t.Fatal(d)
	}
}

func TestRolepermHTTP(t *testing.T) {
	_, mux := h2Gateway(t)
	if out := h2Do(mux, "GET", "/api/roles", ""); !strings.Contains(out, `"found":false`) {
		t.Fatal(out)
	}
	q := "/api/roles/check?" + url.Values{"role": {"editor"}, "action": {"write"}, "path": {"a.go"}}.Encode()
	if out := h2Do(mux, "GET", q, ""); !strings.Contains(out, `"allow":true`) || !strings.Contains(out, `"neutral":true`) {
		t.Fatal(out)
	}
	if out := h2Do(mux, "POST", "/api/roles", `{"roles":{"boss":{}}}`); !strings.Contains(out, `"ok":false`) {
		t.Fatal(out)
	}
	if out := h2Do(mux, "POST", "/api/roles", `{"roles":{"reviewer":{"read_only":true}}}`); !strings.Contains(out, `"ok":true`) {
		t.Fatal(out)
	}
	q = "/api/roles/check?" + url.Values{"role": {"reviewer"}, "action": {"write"}, "path": {"a.go"}}.Encode()
	if out := h2Do(mux, "GET", q, ""); !strings.Contains(out, `"allow":false`) {
		t.Fatal(out)
	}
	if out := h2Do(mux, "GET", "/api/roles", ""); !strings.Contains(out, `"found":true`) {
		t.Fatal(out)
	}
}
