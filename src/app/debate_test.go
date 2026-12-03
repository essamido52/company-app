package app

import (
	"context"
	"testing"
)

func TestStreamD_Debate(t *testing.T) {
	f := &sdFake{}
	res, err := sdDebate(context.Background(), f.llm, "A", "B", "", "topic", 2)
	if err != nil {
		t.Fatal(err)
	}
	// proposer, critic, proposer, critic, judge
	roles := ""
	for _, tr := range res.Turns {
		roles += tr.Role[:1]
	}
	if roles != "pcpcj" || res.Verdict == "" {
		t.Fatalf("roles=%s verdict=%q", roles, res.Verdict)
	}
	if f.calls[len(f.calls)-1] != "A" {
		t.Fatal("judge defaults to proposer model")
	}
	if _, err := sdDebate(context.Background(), f.llm, "A", "A", "", "t", 1); err == nil {
		t.Fatal("same model twice must be refused")
	}
	if _, err := sdDebate(context.Background(), f.llm, "A", "B", "", "", 1); err == nil {
		t.Fatal("empty topic must be refused")
	}
	r2, _ := sdDebate(context.Background(), f.llm, "A", "B", "J", "t", 99)
	if len(r2.Turns) != 7 { // rounds clamped to 3: p, c, p, c, p, c, judge
		t.Fatalf("turns=%d", len(r2.Turns))
	}
	bad := &sdFake{fail: "B"}
	if _, err := sdDebate(context.Background(), bad.llm, "A", "B", "", "t", 1); err == nil {
		t.Fatal("model failure must surface")
	}
}
