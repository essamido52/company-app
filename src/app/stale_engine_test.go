package app

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// /api/version must report the build the window is running, and it must say out loud when
// the engine answering is a different build. A stale engine holding the port made the
// window show the old number and "you are already up to date".
func TestVersionEndpointReportsTheWindowBuildAndFlagsAMismatch(t *testing.T) {
	g := testGW(t)
	srv := httptest.NewServer(g.Handler())
	defer srv.Close()
	ac := &auditClient{t: t, srv: srv}

	code, res := ac.call("GET", "/api/version", nil)
	if code != 200 {
		t.Fatalf("version: %d %v", code, res)
	}
	if res["version"] != Version || res["backend_version"] != Version {
		t.Fatalf("without a window build the endpoint must answer the engine's own version: %v", res)
	}

	t.Setenv("COMPANYAPP_SHELL_VERSION", "native-win-80")
	code, res = ac.call("GET", "/api/version", nil)
	if code != 200 {
		t.Fatalf("version: %d %v", code, res)
	}
	if res["version"] != "native-win-80" {
		t.Fatalf("the window's build must be what version reports: %v", res)
	}
	if res["backend_version"] != Version {
		t.Fatalf("the engine's own build must travel with it: %v", res)
	}
	log, _ := os.ReadFile(filepath.Join(g.P.Logs(), "update.log"))
	if !strings.Contains(string(log), "version mismatch") {
		t.Fatalf("a mismatch must leave a line in the log: %s", log)
	}
}

// The swap helper must kill an engine left running from this folder before it starts the
// new build, wait for the port to come free, and carry on with a reason after a bounded
// wait instead of hanging.
func TestSwapHelperStopsAStaleEngineBeforeStartingTheNewBuild(t *testing.T) {
	install := filepath.Join(t.TempDir(), "Zaynox")
	if err := os.MkdirAll(filepath.Join(install, "_internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	staging := install + ".new"
	os.MkdirAll(staging, 0o755)
	bat, err := writeSwapScript(install, staging, filepath.Join(install, "_internal", "zaynox-backend.exe"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(bat)
	if err != nil {
		t.Fatal(err)
	}
	script := string(b)
	// z276: الضمانات نصها في الـbat ونصها في سكربت القتل، فبنقرا الاتنين
	if pb, perr := os.ReadFile(swapKillScriptPath()); perr == nil {
		script += "\r\n" + string(pb)
	}
	if vb, verr := os.ReadFile(swapVersionScriptPath()); verr == nil {
		script += "\r\n" + string(vb)
	}
	for _, want := range []string{
		"zaynox-backend",
		":killbe",
		// z276: القتل بالمسار المطبّع (حالة الحروف + الشكل المختصر + \\?\\)، ومالك البورت
		"Zaynox-swap-kill.ps1",
		"Get-NetTCPConnection",
		"the port is free",
		"waiting for the window to exit", // the window, not just the engine
		"set WINPID=",                    // and only when the parent really is the window
		"if errorlevel 1 set WINPID=0",   // a backend started from a terminal waits for itself
		"still running after",
		":startnew",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("the swap helper is missing %q", want)
		}
	}
	// the kill must come before the new build starts
	if strings.Index(script, ":killbe") > strings.Index(script, "starting the new build") {
		t.Fatalf("the stale engine must be stopped before the new build starts")
	}
}
