package app

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
)

// z125: من غير أي مفتاح، الشات العادي بيشتغل على المزود المجاني بدون مفتاح،
// والبناء والعمل القوي بيفضلوا مرفوضين (مفيش تشغيل على موديل أضعف).
func TestZ125KeylessChatUsesFreeModel(t *testing.T) {
	g, _ := engGW(t, buildLLM(nil))
	g.Providers = []Provider{pollinationsDefault()}
	if g.hasAnyKey() {
		t.Fatal("مفيش مفاتيح المفروض")
	}
	chat := g.candidates("auto")
	if len(chat) == 0 {
		t.Fatal("الشات العادي فاضي من غير مفتاح")
	}
	if !isPollinationsProvider(chat[0].Prov) {
		t.Fatalf("الشات مش رايح على المزود المجاني: %+v", chat[0].Prov)
	}
	if b := g.candidates("auto-build"); len(b) != 0 {
		t.Fatalf("البناء اشتغل على موديل أضعف: %+v", b)
	}
	if s := g.candidates("auto-strong"); len(s) != 0 {
		t.Fatalf("العمل القوي اشتغل على موديل أضعف: %+v", s)
	}
}

// TestZ125RealKeylessReply is a live check against the real keyless endpoint: no key, no
// account, the program's own request path. Skipped unless ZX_LIVE=1.
func TestZ125RealKeylessReply(t *testing.T) {
	if os.Getenv("ZX_LIVE") != "1" {
		t.Skip("live network check: set ZX_LIVE=1")
	}
	g, _ := engGW(t, buildLLM(nil))
	p := pollinationsDefault()
	req := map[string]any{
		"model":    pollModel,
		"messages": []any{map[string]any{"role": "user", "content": "Reply with exactly: OK"}},
	}
	resp, err := g.pollPost(context.Background(), p, req)
	if err != nil {
		t.Fatalf("الطلب فشل: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 {
		t.Fatalf("رد %d: %s", resp.StatusCode, string(body[:min(len(body), 300)]))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("الرد مش JSON: %v", err)
	}
	if len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		t.Fatalf("رد فاضي: %s", string(body[:min(len(body), 300)]))
	}
	t.Logf("رد حقيقي بدون مفتاح: %q", out.Choices[0].Message.Content)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
