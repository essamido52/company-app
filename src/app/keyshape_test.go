package app

// z242: شكل المفتاح بيتمسك قبل الحفظ، والرسالة بتقول المتوقع ومابتعرضش المفتاح.

import (
	"strings"
	"testing"
)

func TestKeyShapeIsCheckedBeforeSaving(t *testing.T) {
	cases := []struct {
		prov  string
		key   string
		extra map[string]string
		ok    bool
		hint  string
	}{
		{"openrouter", "sk-or-v1-abc123", nil, true, ""},
		{"openrouter", "sk-abc123", nil, false, "sk-or-v1-"},
		{"groq", "gsk_abc", nil, true, ""},
		{"groq", "sk-abc", nil, false, "gsk_"},
		{"google", "AIzaSy123", nil, true, ""},
		{"google", "aiza123", nil, false, "AIza"},
		{"cerebras", "csk-abc", nil, true, ""},
		{"cerebras", "abc", nil, false, "csk-"},
		{"nvidia", "nvapi-abc", nil, true, ""},
		{"nvidia", "abc", nil, false, "nvapi-"},
		{"huggingface", "hf_abc", nil, true, ""},
		{"huggingface", "abc", nil, false, "hf_"},
		{"mistral", "123456789012345678901234", nil, true, ""},
		{"mistral", "short", nil, false, "٢٤"},
		{"cloudflare", "tokentokentokentoken", nil, false, "account_id"},
		{"cloudflare", "tokentokentokentoken", map[string]string{"account_id": "acc"}, true, ""},
		{"custom", "anything-goes", nil, true, ""},
		{"openrouter", "sk-or-v1-abc 123", nil, false, "مسافة"},
		{"openrouter", "   ", nil, false, "اكتب المفتاح"},
	}
	for _, c := range cases {
		p := Provider{ID: c.prov, Name: c.prov}
		why := keyShapeProblem(p, c.key, c.extra)
		if c.ok && why != "" {
			t.Fatalf("%s: مفتاح سليم اترفض: %s", c.prov, why)
		}
		if !c.ok {
			if why == "" {
				t.Fatalf("%s: مفتاح غلط عدّى من غير رفض", c.prov)
			}
			if c.hint != "" && !strings.Contains(why, c.hint) {
				t.Fatalf("%s: الرسالة مش بتقول المتوقع (%q): %s", c.prov, c.hint, why)
			}
			if strings.Contains(why, c.key) && len(strings.TrimSpace(c.key)) > 4 {
				t.Fatalf("%s: الرسالة بتعرض المفتاح نفسه", c.prov)
			}
		}
	}
}

func TestAddAccountRefusesABadKeyShape(t *testing.T) {
	g := testGW(t)
	p := Provider{ID: "groq", Name: "Groq", Enabled: true}
	_, msg, code, err := g.addAccount(p, "مو", "sk-wrong-prefix", nil)
	if err == nil {
		t.Fatal("مفتاح غلط اتحفظ")
	}
	if code < 400 {
		t.Fatalf("كود الرفض مش 4xx: %d", code)
	}
	if !strings.Contains(msg, "gsk_") {
		t.Fatalf("الرسالة مش بتقول المتوقع: %s", msg)
	}
	g.mu.Lock()
	n := len(g.Accounts)
	g.mu.Unlock()
	if n != 0 {
		t.Fatal("الحساب الغلط اتضاف للقايمة")
	}
}
