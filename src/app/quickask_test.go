package app

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestStreamCQuickAsk(t *testing.T) {
	g := testGW(t)
	var seen []Msg
	var model string
	old := scQuickLLMFn
	scQuickLLMFn = func(ctx context.Context, gw *Gateway, m, project string, msgs []Msg) (string, string, error) {
		model = m
		seen = msgs
		return "  رد سريع  ", "fake-light", nil
	}
	defer func() { scQuickLLMFn = old }()

	code, out := scPost(t, g, "/api/quick-ask", map[string]any{"question": "يعني إيه mutex؟"})
	if code != 200 || out["ok"] != true {
		t.Fatalf("quick ask: %d %v", code, out)
	}
	if out["answer"] != "رد سريع" {
		t.Fatalf("answer = %v", out["answer"])
	}
	if model != "auto-light" {
		t.Fatalf("default model = %q", model)
	}
	if len(seen) != 2 || seen[0].Role != "system" || !strings.Contains(seen[1].Content, "mutex") {
		t.Fatalf("messages sent = %+v", seen)
	}
}

func TestStreamCQuickAskNoModel(t *testing.T) {
	g := testGW(t)
	old := scQuickLLMFn
	scQuickLLMFn = func(ctx context.Context, gw *Gateway, m, project string, msgs []Msg) (string, string, error) {
		return "", "", errNoModels
	}
	defer func() { scQuickLLMFn = old }()
	code, out := scPost(t, g, "/api/quick-ask", map[string]any{"question": "سؤال"})
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	if out["ok"] != false || out["hint"] == nil {
		t.Fatalf("no-model answer should be neutral: %v", out)
	}
}

func TestStreamCQuickAskEmptyQuestion(t *testing.T) {
	g := testGW(t)
	old := scQuickLLMFn
	scQuickLLMFn = func(ctx context.Context, gw *Gateway, m, project string, msgs []Msg) (string, string, error) {
		return "", "", errors.New("must not be called")
	}
	defer func() { scQuickLLMFn = old }()
	code, _ := scPost(t, g, "/api/quick-ask", map[string]any{"question": "   "})
	if code != 400 {
		t.Fatalf("empty question should be refused, code = %d", code)
	}
}
