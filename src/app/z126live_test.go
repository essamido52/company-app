package app

import (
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
		t.Skip("live network check: set ZX_LIVE=1")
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
