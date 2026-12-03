package app

import (
	"os"
	"strings"
	"testing"
)

func TestStreamCBulkParse(t *testing.T) {
	text := `# مفاتيح جديدة
groq | حساب 1 | gsk_aaa
groq,حساب 2,gsk_bbb
openrouter: sk-or-ccc
سطر غلط من غير فاصل
groq | مكرر | gsk_aaa
`
	lines, skipped := scParseBulkKeys(text)
	if len(lines) != 3 {
		t.Fatalf("lines = %d: %+v", len(lines), lines)
	}
	if lines[0].Provider != "groq" || lines[0].Label != "حساب 1" || lines[0].Key != "gsk_aaa" {
		t.Fatalf("first = %+v", lines[0])
	}
	if lines[2].Provider != "openrouter" || lines[2].Key != "sk-or-ccc" {
		t.Fatalf("third = %+v", lines[2])
	}
	if len(skipped) != 2 {
		t.Fatalf("skipped = %+v", skipped)
	}
}

func TestStreamCBulkAddAndDedupe(t *testing.T) {
	g := testGW(t)
	g.Providers = []Provider{{ID: "groq", Name: "Groq", Enabled: true}, {ID: "openrouter", Name: "OpenRouter", Enabled: true}}
	g.Accounts = []Account{{ID: "old", Provider: "groq", Label: "قديم", Key: "gsk_aaa", Enabled: true}}
	text := "groq | جديد | gsk_bbb\nunknown | س | key-1\nopenrouter | ثاني | sk-or-ccc\ngroq | مكرر | gsk_aaa\n"
	added, skipped, err := g.scBulkAdd(text, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(added) != 2 {
		t.Fatalf("added = %+v", added)
	}
	if len(g.Accounts) != 1 {
		t.Fatal("a dry run must not add accounts")
	}
	added, skipped, err = g.scBulkAdd(text, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(added) != 2 || len(g.Accounts) != 3 {
		t.Fatalf("added = %d, accounts = %d", len(added), len(g.Accounts))
	}
	if _, err := os.Stat(g.P.Accounts()); err != nil {
		t.Fatalf("accounts file not written: %v", err)
	}
	joined := ""
	for _, s := range skipped {
		joined += s.Reason + "\n"
	}
	if !strings.Contains(joined, "unknown") {
		t.Fatalf("unknown provider not reported: %v", skipped)
	}
}

func TestStreamCBulkHandler(t *testing.T) {
	g := testGW(t)
	g.Providers = []Provider{{ID: "groq", Name: "Groq", Enabled: true}}
	code, out := scPost(t, g, "/api/accounts/bulk", map[string]any{"text": "groq | أ | key-9", "dry_run": true})
	if code != 200 || out["added"] != float64(1) {
		t.Fatalf("handler: %d %v", code, out)
	}
	code, _ = scPost(t, g, "/api/accounts/bulk", map[string]any{"text": "  "})
	if code != 400 {
		t.Fatalf("empty text should be refused, code = %d", code)
	}
}
