package app

// C22: register the app to start with the system. Windows only; on every other
// system this is a neutral no-op that says so.

import (
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

const scAutostartKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
const scAutostartName = "Zaynox"

// scAutostartOS and scAutostartExec are variables so the test can drive the
// Windows branch on any machine.
var scAutostartOS = runtime.GOOS

var scAutostartExec = func(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func scAutostartSupported() bool { return scAutostartOS == "windows" }

// scAutostartArgs is the exact reg.exe call for on and off.
func scAutostartArgs(exePath string, on bool) []string {
	if on {
		return []string{"add", scAutostartKey, "/v", scAutostartName, "/t", "REG_SZ", "/d", exePath, "/f"}
	}
	return []string{"delete", scAutostartKey, "/v", scAutostartName, "/f"}
}

// scAutostartSet turns the startup entry on or off and reports what happened.
func scAutostartSet(exePath string, on bool) (bool, string) {
	if !scAutostartSupported() {
		return false, "التشغيل التلقائي مع النظام متاح على ويندوز بس. على النظام ده البرنامج بيتشغل يدوي، ومفيش أي حاجة اتغيرت."
	}
	exePath = strings.TrimSpace(exePath)
	if on && exePath == "" {
		return false, "مش عارف مسار البرنامج، فمش هقدر أسجله يشتغل مع النظام."
	}
	out, err := scAutostartExec("reg", scAutostartArgs(exePath, on)...)
	if err != nil {
		return false, "تسجيل التشغيل التلقائي مافيش: " + redact(out+err.Error())
	}
	if on {
		return true, "البرنامج اتسجل يشتغل مع الويندوز"
	}
	return true, "البرنامج اتشال من التشغيل التلقائي"
}

func (g *Gateway) handleAutostart(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		out := map[string]any{"supported": scAutostartSupported(), "os": scAutostartOS, "name": scAutostartName}
		if !scAutostartSupported() {
			out["hint"] = "التشغيل التلقائي مع النظام على ويندوز بس. هنا الاختيار بيظهر كأنه مش متاح، ومفيش أي حاجة بتتغير."
		}
		jsonOut(w, out)
		return
	}
	var in struct {
		Enabled bool   `json:"enabled"`
		ExePath string `json:"exe_path"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	path := strings.TrimSpace(in.ExePath)
	if path == "" {
		if p, err := os.Executable(); err == nil {
			path = p
		}
	}
	ok, msg := scAutostartSet(path, in.Enabled)
	jsonOut(w, map[string]any{"ok": ok, "supported": scAutostartSupported(), "enabled": in.Enabled, "detail": msg})
}
