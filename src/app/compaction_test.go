package app

import (
	"context"
	"strings"
	"testing"
)

func TestStreamD_Compaction(t *testing.T) {
	f := &sdFake{}
	small := []Msg{{"user", "hi"}, {"assistant", "yo"}}
	out, did, _, err := sdCompact(context.Background(), f.llm, "m", small, 1000, 2)
	if err != nil || did || len(out) != 2 || len(f.calls) != 0 {
		t.Fatal("under the limit nothing changes")
	}
	var big []Msg
	for i := 0; i < 20; i++ {
		big = append(big, Msg{"user", strings.Repeat("كلام طويل ", 100)})
	}
	out, did, sum, err := sdCompact(context.Background(), f.llm, "m", big, 500, 4)
	if err != nil || !did || sum == "" {
		t.Fatalf("%v %v", err, did)
	}
	if len(out) != 5 || out[0].Role != "system" || !strings.Contains(out[0].Content, "ملخص") {
		t.Fatalf("shape: %d %+v", len(out), out[0])
	}
	if sdMsgsTokens(out) >= sdMsgsTokens(big) {
		t.Fatal("must be smaller")
	}
	bad := &sdFake{fail: "m"}
	out2, did2, _, err := sdCompact(context.Background(), bad.llm, "m", big, 500, 4)
	if err == nil || did2 || len(out2) != len(big) {
		t.Fatal("on failure the conversation stays intact")
	}
}
