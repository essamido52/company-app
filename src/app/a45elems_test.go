package app

// 45, the part Mo asked for on 6 December: every control on every page carries one short line
// from the same catalog. The list of controls is the one measured in the browser
// (docs/ui-controls.json), so a page that grows a control without a line fails here instead of
// being found by hand later.

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

type uiControl struct {
	Key   string `json:"key"`
	Tag   string `json:"tag"`
	Label string `json:"label"`
	ID    string `json:"id"`
}

func uiControls(t *testing.T) map[string][]uiControl {
	t.Helper()
	b, err := os.ReadFile("../../docs/ui-controls.json")
	if err != nil {
		t.Fatalf("قايمة عناصر الصفحات لازم تكون موجودة: %v", err)
	}
	var m map[string][]uiControl
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if len(m) < 17 {
		t.Fatalf("لازم كل الصفحات الـ17: %d", len(m))
	}
	return m
}

func TestEveryControlOnEveryPageHasItsOwnLine(t *testing.T) {
	ctrl := uiControls(t)
	help := elemHelp()
	var missing []string
	for page, list := range ctrl {
		for _, c := range list {
			if strings.TrimSpace(help[page][c.Key]) == "" {
				missing = append(missing, page+" → "+c.Key)
			}
		}
	}
	if len(missing) > 0 {
		t.Fatalf("%d عنصر من غير شرح: %s", len(missing), strings.Join(missing, " | "))
	}
}

func TestEveryLinePointsAtAControlThatIsReallyThere(t *testing.T) {
	ctrl := uiControls(t)
	help := elemHelp()
	var ghosts []string
	for page, lines := range help {
		real := map[string]bool{}
		for _, c := range ctrl[page] {
			real[c.Key] = true
		}
		for key := range lines {
			if key == "*" {
				continue // the shared line for controls that repeat per record
			}
			if !real[key] {
				ghosts = append(ghosts, page+" → "+key)
			}
		}
	}
	if len(ghosts) > 0 {
		t.Fatalf("%d شرح بيشاور على عنصر مش موجود: %s", len(ghosts), strings.Join(ghosts, " | "))
	}
}

func TestEveryLineIsShortAndSaysWhatHowAndWhatIf(t *testing.T) {
	help := elemHelp()
	for page, lines := range help {
		for key, line := range lines {
			if n := utf8.RuneCountInString(line); n > 130 {
				t.Errorf("%s → %s: السطر طويل (%d حرف)", page, key, n)
			}
			if !strings.Contains(line, "·") {
				t.Errorf("%s → %s: السطر لازم يفصل بين بيعمل إيه وإزاي ولو مش مظبوط", page, key)
			}
		}
	}
}

func TestTheRunbookServesTheLinesWithThePages(t *testing.T) {
	g := testGW(t)
	r := localReq("GET", "http://127.0.0.1/api/runbook", nil)
	r.Header.Set("X-Owner-Token", g.ownerToken)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"elements"`) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "بيحفظ السيرفر") {
		t.Fatal("الشرح نفسه لازم يكون في الرد")
	}
}
