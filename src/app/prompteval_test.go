package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStreamEPromptEval(t *testing.T) {
	g := testGW(t)
	calls := 0
	fake := func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		calls++
		if model == "bad" {
			return "", "", context.DeadlineExceeded
		}
		if model == "weak" {
			return "hi", model, nil
		}
		return "The answer is 42, أهلا", model, nil
	}
	suite := PromptEvalSuite{Name: "s1", Models: []string{"good", "weak", "bad"}, Cases: []PromptEvalCase{
		{Name: "has42", Input: "q", Contains: []string{"42"}},
		{Name: "regex", Input: "q", Regex: `answer is \d+`, NotContains: []string{"sorry"}},
	}}
	run := g.runPromptEval(context.Background(), fake, suite)
	if calls != 6 {
		t.Fatalf("calls=%d", calls)
	}
	if run.Models[0].Passed != 2 || run.Models[1].Failed != 2 || run.Models[2].Failed != 2 || run.Models[2].Results[0].Error == "" {
		t.Fatalf("bad results: %+v", run)
	}
	if got := g.peRead(10); len(got) != 1 || got[0].Suite != "s1" {
		t.Fatalf("log: %+v", got)
	}
	if ok, why := peCheck(PromptEvalCase{MaxLen: 2}, "abc"); ok || why == "" {
		t.Fatal("maxlen")
	}
	if ok, _ := peCheck(PromptEvalCase{Regex: "("}, "x"); ok {
		t.Fatal("bad regex must fail")
	}
}

func TestStreamEPromptEvalHTTP(t *testing.T) {
	g := testGW(t)
	peFakeLLM = func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		return "pong " + msgs[0].Content, model, nil
	}
	defer func() { peFakeLLM = nil }()
	mux := http.NewServeMux()
	g.registerStreamE(mux)
	body := `{"name":"h","models":["m1"],"cases":[{"input":"ping","contains":["pong ping"]}]}`
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/evals/run", strings.NewReader(body)))
	var run PromptEvalRun
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &run) != nil || run.Models[0].Passed != 1 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/evals?limit=5", nil))
	if !strings.Contains(rec.Body.String(), `"suite":"h"`) {
		t.Fatal(rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/evals/run", strings.NewReader(`{}`)))
	if rec.Code != 400 {
		t.Fatal(rec.Code)
	}
}
