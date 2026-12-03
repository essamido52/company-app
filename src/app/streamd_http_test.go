package app

import "testing"

// These two handlers call the real gateway model path, which has no accounts in a
// test. They must answer with a clear error (not a panic, not a 5xx crash) and
// must reject bad input before any model call.
func TestStreamD_ModelHandlersRejectBadInput(t *testing.T) {
	g := sdTestGW(t)
	m := sdMux(g)
	if c, _ := sdDo(t, m, "POST", "/api/d/debate", map[string]any{"model_a": "x", "model_b": "x", "topic": "t"}); c != 400 {
		t.Fatalf("same model: %d", c)
	}
	if c, _ := sdDo(t, m, "POST", "/api/d/debate", map[string]any{"model_a": "a|1", "model_b": "b|2", "topic": ""}); c != 400 {
		t.Fatal("empty topic")
	}
	_, o := sdDo(t, m, "POST", "/api/d/compact", map[string]any{"model": "m", "limit": 100000, "messages": []map[string]string{{"role": "user", "content": "hi"}}})
	if o["compacted"] != false || o["tokens_before"] == float64(0) {
		t.Fatalf("under limit: %v", o)
	}
}
