//go:build zxlive

// These are live network checks: they only exist when the binary is built with
// -tags zxlive (and ZX_LIVE=1), so the normal test matrix never skips them.

package app

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// z126 live: تشغيل كامل من غير أي مفتاح، من غير أي إعداد، لحد كود بيتبني بـgo build
// بره البرنامج. اختياري: ZX_LIVE=1.
func TestZ126LiveKeylessBuildProducesBuildableCode(t *testing.T) {
	if os.Getenv("ZX_LIVE") != "1" {
		t.Skip("ENV-SKIP: live network check: set ZX_LIVE=1")
	}
	g := testGW(t)
	g.Mem = openTestStore(t, g.P.Root)
	e := g.engine()
	e.Retry = 3 * time.Second
	g.Providers = []Provider{pollinationsDefault()}
	g.Models = map[string][]string{}
	s5Project(t, g, "plive", 1)
	start := time.Now()
	if err := e.Start("plive"); err != nil {
		t.Fatalf("التشغيل مرفوض: %v", err)
	}
	deadline := time.Now().Add(85 * time.Second)
	dir := filepath.Join(g.P.Root, "projects", "plive")
	accepted := false
	for time.Now().Before(deadline) {
		if m, _ := filepath.Glob(filepath.Join(dir, "*.go")); len(m) > 0 {
			accepted = true
			break
		}
		time.Sleep(2 * time.Second)
	}
	if !accepted {
		ev, _ := e.Events("plive", 0, 400)
		var tail []string
		for _, x := range ev {
			tail = append(tail, x.Text)
		}
		if len(tail) > 12 {
			tail = tail[len(tail)-12:]
		}
		t.Fatalf("مفيش قبول بعد %v. آخر الأحداث:\n%s", time.Since(start).Round(time.Second), strings.Join(tail, "\n"))
	}
	calls := 0
	if ev, _ := e.Events("plive", 0, 400); true {
		for _, x := range ev {
			if strings.Contains(x.Text, "نداء") {
				calls++
			}
		}
	}
	ownMod := false
	if _, e := os.Stat(filepath.Join(dir, "go.mod")); e == nil {
		ownMod = true
	}
	buildDir := dir
	if !ownMod {
		buildDir = t.TempDir()
		files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
		for _, f := range files {
			b, _ := os.ReadFile(f)
			os.WriteFile(filepath.Join(buildDir, filepath.Base(f)), b, 0o644)
		}
		os.WriteFile(filepath.Join(buildDir, "go.mod"), []byte("module live\n\ngo 1.21\n"), 0o644)
	}
	// build ./... fails on a package main with no main function (the model wrote a
	// library plus a test), so the honest compile check is vet then test
	cmd := exec.Command("go", "vet", "./...")
	cmd.Dir = buildDir
	out, err := cmd.CombinedOutput()
	if err == nil {
		cmd = exec.Command("go", "test", "./...")
		cmd.Dir = buildDir
		out, err = cmd.CombinedOutput()
	}
	if err == nil && !ownMod {
		t.Logf("بيتبني بعد ما ضفت go.mod في نسخة (الموديل مكتوبوش بنفسه)")
	}
	if err != nil {
		t.Fatalf("الكود اللي طلع مش بيتبني: %v\n%s", err, string(out))
	}
	t.Logf("نجح: %d نداء موديل، %v، والكود بيتبني", calls, time.Since(start).Round(time.Second))
}

// TestZ125RealKeylessReply is a live check against the real keyless endpoint: no key, no
// account, the program's own request path. Skipped unless ZX_LIVE=1.
func TestZ125RealKeylessReply(t *testing.T) {
	if os.Getenv("ZX_LIVE") != "1" {
		t.Skip("ENV-SKIP: live network check: set ZX_LIVE=1")
	}
	g, _ := engGW(t, buildLLM(nil))
	p := pollinationsDefault()
	req := map[string]any{
		"model":    pollModel,
		"messages": []any{map[string]any{"role": "user", "content": "Reply with exactly: OK"}},
	}
	resp, _, err := g.pollPost(context.Background(), p, req)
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
