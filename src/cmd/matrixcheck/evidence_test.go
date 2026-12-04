package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadEvidence(t *testing.T) {
	d := t.TempDir()
	w := func(name, body string) string {
		p := filepath.Join(d, name)
		os.WriteFile(p, []byte(body), 0o644)
		return p
	}
	good := `{"requirement":"A23","strength":"real","commit":"abc","date":"2026-12-04","exit_code":0,"cases":[{"pass":true},{"pass":true}]}`
	if s, err := loadEvidence(w("g.json", good), "A23"); err != nil || s != "real" {
		t.Fatalf("good evidence rejected: %v %q", err, s)
	}
	bad := map[string]string{
		"wrong id":  good,
		"fail case": `{"requirement":"A23","strength":"real","commit":"abc","date":"d","cases":[{"pass":true},{"pass":false}]}`,
		"no commit": `{"requirement":"A23","strength":"real","date":"d","cases":[{"pass":true}]}`,
		"bad str":   `{"requirement":"A23","strength":"strong","commit":"abc","date":"d","cases":[{"pass":true}]}`,
		"exit 1":    `{"requirement":"A23","strength":"real","commit":"abc","date":"d","exit_code":1,"cases":[{"pass":true}]}`,
		"no cases":  `{"requirement":"A23","strength":"real","commit":"abc","date":"d","cases":[]}`,
	}
	for name, body := range bad {
		id := "A23"
		if name == "wrong id" {
			id = "A99"
		}
		if _, err := loadEvidence(w("b.json", body), id); err == nil {
			t.Errorf("%s: should be rejected", name)
		}
	}
	if _, err := loadEvidence(filepath.Join(d, "missing.json"), "A23"); err == nil {
		t.Error("missing file should be rejected")
	}
}

func TestDeferredLabelsAreNotCovered(t *testing.T) {
	for k, v := range deferredLabels {
		if len(v) < 8 || v[:8] != "DEFERRED" {
			t.Errorf("%s label %q must start with DEFERRED", k, v)
		}
	}
	if _, ok := deferredLabels["real"]; ok {
		t.Error("real must never be a deferred strength")
	}
	if _, ok := deferredLabels["declined"]; ok {
		t.Error("declined is its own state, not deferred: there is nothing to build later")
	}
	// declined: the user's decision. Its own label, never DEFERRED, never uncovered.
	lab, ok := declinedLabels["declined"]
	if !ok || !strings.HasPrefix(lab, "DECLINED") {
		t.Fatalf("declined label = %q, want a DECLINED label", lab)
	}
	for k := range declinedLabels {
		if _, clash := deferredLabels[k]; clash {
			t.Errorf("%s is in both the deferred and the declined labels", k)
		}
	}
	if _, ok := declinedLabels["real"]; ok {
		t.Error("real must never be a declined strength")
	}
}
