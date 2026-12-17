package app

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestStreamCNotifyOnlyForLongTasks(t *testing.T) {
	var sent int
	old := scNotifySend
	scNotifySend = func(title, body string) (bool, string) {
		sent++
		return true, "ok"
	}
	defer func() { scNotifySend = old }()

	ok, detail, long := scNotifyLongTask("مهمة", "خلصت", 30*time.Second, 2*time.Minute)
	if ok || long || sent != 0 {
		t.Fatalf("short task should not notify: %v %q %v", ok, detail, long)
	}
	ok, _, long = scNotifyLongTask("مهمة", "خلصت", 10*time.Minute, 2*time.Minute)
	if !ok || !long || sent != 1 {
		t.Fatalf("long task should notify once: %v %v %d", ok, long, sent)
	}
}

func TestStreamCNotifyPlatformOnThisOS(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ENV-SKIP: windows branch is not tested here")
	}
	ok, detail := scPlatformNotify("عنوان", "نص")
	if ok {
		t.Fatal("no toast outside windows")
	}
	if !strings.Contains(detail, "ويندوز") {
		t.Fatalf("detail = %q", detail)
	}
}

func TestStreamCNotifyToastScriptEscapes(t *testing.T) {
	s := scToastScript("عنوان 'غريب'", "سطر\r\nتاني")
	if strings.Contains(s, "\r") {
		t.Fatal("carriage returns must be stripped from the script")
	}
	if !strings.Contains(s, "''") {
		t.Fatalf("single quotes not escaped: %s", s)
	}
}

func TestStreamCNotifyHandlerDryRun(t *testing.T) {
	g := testGW(t)
	code, out := scPost(t, g, "/api/notify", map[string]any{"title": "تجربة", "dry_run": true})
	if code != 200 || out["sent"] != false {
		t.Fatalf("dry run: %d %v", code, out)
	}
}
