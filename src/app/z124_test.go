package app

import (
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakePad and fakePause make the fake archive big enough and slow enough to show progress.
var fakePad int
var fakePause time.Duration

// z124: التنزيل بيبلّغ عن تقدمه من الـContent-Length الحقيقي، وبيقوl «واقف» لما النت يسكت.
func TestZ124DownloadReportsProgressAndStall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ENV-SKIP: PATH swap is unix-only")
	}
	z123Project(t)
	z123NoPath(t)

	oldEvery, oldStall := goProgressStep(), goStallWait()
	setGoProgressKnobs(8<<10, 150*time.Millisecond)
	fakePad, fakePause = 96<<10, 400*time.Millisecond
	defer func() {
		setGoProgressKnobs(oldEvery, oldStall)
		fakePad, fakePause = 0, 0
	}()

	oldBase := toolchainBase
	toolchainBase = fakeGoToolchain(t).URL
	defer func() { toolchainBase = oldBase }()

	var mu sync.Mutex
	var lines []string
	if _, err := InstallGo(ToolsRootNow(), func(s string) { mu.Lock(); lines = append(lines, s); mu.Unlock() }); err != nil {
		t.Fatalf("التنزيل فشل: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	prog, stall := false, false
	for _, l := range lines {
		if strings.Contains(l, "نزّل") {
			prog = true
		}
		if strings.Contains(l, "واقف") {
			stall = true
		}
	}
	if !prog {
		t.Fatalf("مفيش سطر تقدم بالنسبة الحقيقية: %q", lines)
	}
	if !stall {
		t.Fatalf("مفيش سطر «واقف» لما التنزيل سكت: %q", lines)
	}
}
