package app

import "testing"

func TestStreamCContextTokens(t *testing.T) {
	en := scEstimateTokens("this is a short english sentence")
	ar := scEstimateTokens("دي جملة عربية قصيرة")
	if en <= 0 || ar <= 0 {
		t.Fatalf("en = %d, ar = %d", en, ar)
	}
	if scEstimateTokens("") != 0 {
		t.Fatal("empty text must be zero tokens")
	}
	long := scEstimateTokens("hello world hello world hello world hello world")
	if long <= scEstimateTokens("hello world") {
		t.Fatal("longer text must estimate more tokens")
	}
}

func TestStreamCContextLimit(t *testing.T) {
	if n, src := scContextLimit("gpt-4o", nil); n != 128000 || src != "table" {
		t.Fatalf("gpt-4o = %d %s", n, src)
	}
	if n, src := scContextLimit("claude-3-5-sonnet", nil); n != 200000 || src != "table" {
		t.Fatalf("claude = %d %s", n, src)
	}
	if n, src := scContextLimit("mystery-model", nil); n != scLimitDefault || src != "default" {
		t.Fatalf("unknown = %d %s", n, src)
	}
	if n, src := scContextLimit("gpt-4o", map[string]int{"gpt-4o": 4096}); n != 4096 || src != "settings" {
		t.Fatalf("override = %d %s", n, src)
	}
}

func TestStreamCContextLevels(t *testing.T) {
	m := scMeterFor("gpt-4o", 1000, 128000, "table")
	if m.Level != "ok" || m.Remaining != 127000 {
		t.Fatalf("ok case = %+v", m)
	}
	m = scMeterFor("gpt-4o", 120000, 128000, "table")
	if m.Level != "near" || m.Hint == "" {
		t.Fatalf("near case = %+v", m)
	}
	m = scMeterFor("small", 5000, 4096, "settings")
	if m.Level != "over" || m.Remaining != 0 {
		t.Fatalf("over case = %+v", m)
	}
}

func TestStreamCContextMeterHandler(t *testing.T) {
	g := testGW(t)
	code, out := scPost(t, g, "/api/context/meter", map[string]any{
		"model":    "gpt-4o",
		"messages": []map[string]string{{"role": "user", "content": "اشرح mutex باختصار"}},
	})
	if code != 200 || out["ok"] != true {
		t.Fatalf("meter: %d %v", code, out)
	}
	meter, _ := out["meter"].(map[string]any)
	if meter["limit"] != float64(128000) {
		t.Fatalf("limit = %v", meter["limit"])
	}
	if meter["tokens"].(float64) <= 0 {
		t.Fatalf("tokens = %v", meter["tokens"])
	}
}
