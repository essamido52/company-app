package app

// Desktop shell: the Go server and web UI stay exactly as they are (frozen), and
// this file turns them into a regular desktop app: one double-click opens a real
// app window (browser app mode, no address bar, own taskbar entry) instead of a
// browser tab, a second launch focuses the running instance instead of dying,
// and the app runs natively on Windows and Linux from the same codebase.
//
// Linux-inside: the honest options are a native Linux build of the app itself
// (shipped from the same updater) and WSL2 integration on Windows, detected here.
// A bundled VM or container inside the exe is not realistic (hundreds of MB,
// hypervisor rights), so it is deliberately not offered.

import (
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

type shellPick struct {
	Name string
	Args []string
}

// injectable for tests
var (
	lookPathFn  = exec.LookPath
	fileExistFn = func(p string) bool { _, err := os.Stat(p); return err == nil }
	goosNow     = runtime.GOOS
)

// shellCommand picks the best app-window launcher for the OS. Edge ships with
// Windows 10/11 and Chromium-family browsers give a real app window via --app=.
// Returns ok=false when only the plain browser fallback makes sense.
func shellCommand(url string) (shellPick, bool) {
	switch goosNow {
	case "windows":
		// real Windows paths, built by hand so the logic tests the same on any OS
		for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles")} {
			if base == "" {
				continue
			}
			c := base + `\Microsoft\Edge\Application\msedge.exe`
			if fileExistFn(c) {
				return shellPick{c, []string{"--app=" + url}}, true
			}
		}
		if p, err := lookPathFn("msedge"); err == nil {
			return shellPick{p, []string{"--app=" + url}}, true
		}
		if p, err := lookPathFn("chrome"); err == nil {
			return shellPick{p, []string{"--app=" + url}}, true
		}
	case "darwin":
		if p, err := lookPathFn("open"); err == nil {
			if fileExistFn("/Applications/Google Chrome.app") {
				return shellPick{p, []string{"-na", "Google Chrome", "--args", "--app=" + url}}, true
			}
			return shellPick{p, []string{url}}, true
		}
	default: // linux and the other unixes
		for _, b := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "microsoft-edge", "brave-browser"} {
			if p, err := lookPathFn(b); err == nil {
				return shellPick{p, []string{"--app=" + url}}, true
			}
		}
		if p, err := lookPathFn("firefox"); err == nil { // no app mode, still a dedicated window
			return shellPick{p, []string{"--new-window", url}}, true
		}
		if p, err := lookPathFn("xdg-open"); err == nil {
			return shellPick{p, []string{url}}, true
		}
	}
	return shellPick{}, false
}

// openDesktop opens the UI as a desktop window, falling back to the plain browser.
func openDesktop(u string) {
	if bundledRuntime(u) {
		return
	}
	if pick, ok := shellCommand(u); ok {
		cmd := hiddenCommand(pick.Name, pick.Args...)
		hideWindow(cmd)
		if cmd.Start() == nil {
			return
		}
	}
	openBrowser(u)
}

// ---- Linux-inside via WSL2 on Windows ----

type wslStatus struct {
	State   string   `json:"state"` // native-linux | installed | missing | unknown
	Distros []string `json:"distros,omitempty"`
	Note    string   `json:"note"`
	Checked string   `json:"checked"`
}

var wslRunFn = func(name string, args ...string) ([]byte, error) {
	cmd := hiddenCommand(name, args...)
	hideWindow(cmd)
	return cmd.Output()
}

// parseWSLDistros reads `wsl.exe -l -q` output, which is UTF-16LE on Windows.
func parseWSLDistros(b []byte) []string {
	s := string(b)
	if len(b) >= 2 && (b[0] == 0xff && b[1] == 0xfe || strings.Count(s, "\x00") > len(s)/4) {
		u16 := make([]uint16, 0, len(b)/2)
		for i := 0; i+1 < len(b); i += 2 {
			u16 = append(u16, uint16(b[i])|uint16(b[i+1])<<8)
		}
		s = string(utf16.Decode(u16))
	}
	s = strings.TrimPrefix(s, "\ufeff")
	var out []string
	for _, line := range strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' }) {
		line = strings.TrimSpace(strings.ReplaceAll(line, "\x00", ""))
		line = strings.TrimPrefix(line, "(Default)")
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func detectWSL() wslStatus {
	now := time.Now().Format("15:04 02/01")
	switch goosNow {
	case "linux":
		return wslStatus{State: "native-linux", Checked: now, Note: "البرنامج شغال على لينكس أصلي، النظام التاني موجود من غير WSL."}
	case "windows":
	default:
		return wslStatus{State: "unknown", Checked: now, Note: "تكامل WSL متاح على ويندوز بس."}
	}
	if _, err := lookPathFn("wsl.exe"); err != nil {
		return wslStatus{State: "missing", Checked: now, Note: "WSL مش متثبت. التثبيت محتاج صلاحيات المدير وإعادة تشغيل الجهاز، ومفيش طريقة تتعمل لوحدها من غير علمك."}
	}
	out, err := wslRunFn("wsl.exe", "-l", "-q")
	if err != nil {
		return wslStatus{State: "missing", Checked: now, Note: "WSL مش متثبت أو مش جاهز. التثبيت محتاج صلاحيات المدير وإعادة تشغيل."}
	}
	distros := parseWSLDistros(out)
	if len(distros) == 0 {
		return wslStatus{State: "missing", Checked: now, Note: "WSL متثبت لكن مفيش توزيعة لينكس جواه. زرار التثبيت تحت هيضيف Ubuntu."}
	}
	return wslStatus{State: "installed", Distros: distros, Checked: now, Note: "WSL شغال، البرنامج يقدر يستخدمه للينكس جوه ويندوز."}
}

// wslCache avoids shelling out to wsl.exe on every ops poll.
var wslCache struct {
	mu sync.Mutex
	st wslStatus
	at time.Time
}

func cachedWSL() wslStatus {
	wslCache.mu.Lock()
	defer wslCache.mu.Unlock()
	if time.Since(wslCache.at) > 5*time.Minute {
		wslCache.st = detectWSL()
		wslCache.at = time.Now()
	}
	return wslCache.st
}

func (g *Gateway) registerDesktop(mux *http.ServeMux) {
	mux.HandleFunc("/api/linux/status", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, cachedWSL())
	})
	// explicit refresh: drop the cached answer and look again now
	mux.HandleFunc("/api/linux/refresh", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, 405, "POST only")
			return
		}
		wslCache.mu.Lock()
		wslCache.at = time.Time{}
		wslCache.mu.Unlock()
		jsonOut(w, cachedWSL())
	})
	mux.HandleFunc("/api/linux/install", func(w http.ResponseWriter, r *http.Request) {
		if goosNow != "windows" {
			writeErr(w, 400, "تثبيت WSL بيكون على ويندوز بس")
			return
		}
		// Mo pressed the button himself: that press is the approval. The command
		// still needs admin rights and a restart, which the UI says up front.
		cmd := hiddenCommand("wsl.exe", "--install", "-d", "Ubuntu")
		hideWindow(cmd)
		if err := cmd.Start(); err != nil {
			writeErr(w, 500, "مقدرتش أبدأ التثبيت: "+err.Error())
			return
		}
		wslCache.at = time.Time{} // force a fresh detection next read
		jsonOut(w, map[string]string{"message": "التثبيت بدأ. ويندوز هيطلب صلاحيات المدير، وبعد ما يخلص لازم تعيد تشغيل الجهاز مرة واحدة، وبعدها البرنامج هيلاقي لينكس لوحده."})
	})
}
