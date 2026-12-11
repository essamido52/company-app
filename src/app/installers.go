package app

// On-demand installer registry: heavy tools and language runtimes that are too
// big or too admin-bound to bundle. One click runs the platform's own package
// manager (winget on Windows, apt/dnf/pacman on Linux). Every entry names its
// license and whether it needs admin, and the UI shows both before the click.
// Nothing installs by itself; Mo's click on the button is the approval.

import (
	"net/http"
	"os/exec"
	"runtime"
)

type installerEntry struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Category   string   `json:"category"` // language | security | ai
	License    string   `json:"license"`
	NeedsAdmin bool     `json:"needs_admin"`
	Note       string   `json:"note"`
	Windows    []string `json:"windows"` // argv for winget
	Linux      []string `json:"linux"`   // argv for the detected package manager
}

var installerRegistry = []installerEntry{
	{"python", "Python 3", "language", "PSF", true, "تحليل وأتمتة وأدوات أمن", []string{"winget", "install", "-e", "--id", "Python.Python.3.12", "--accept-source-agreements", "--accept-package-agreements"}, []string{"python3"}},
	{"nodejs", "Node.js LTS", "language", "MIT", true, "تشغيل مشاريع JS", []string{"winget", "install", "-e", "--id", "OpenJS.NodeJS.LTS", "--accept-source-agreements", "--accept-package-agreements"}, []string{"nodejs"}},
	{"golang", "Go", "language", "BSD-3", true, "لغة البرنامج ده نفسه", []string{"winget", "install", "-e", "--id", "GoLang.Go", "--accept-source-agreements", "--accept-package-agreements"}, []string{"golang"}},
	{"rust", "Rust", "language", "MIT/Apache-2.0", false, "أمان الذاكرة والأداء", []string{"winget", "install", "-e", "--id", "Rustlang.Rustup", "--accept-source-agreements", "--accept-package-agreements"}, []string{"rustup"}},
	{"git", "Git", "language", "GPL-2.0", true, "إدارة نسخ المشاريع", []string{"winget", "install", "-e", "--id", "Git.Git", "--accept-source-agreements", "--accept-package-agreements"}, []string{"git"}},
	{"nmap", "Nmap", "security", "NPSL (مبنية على GPL)", true, "فحص الشبكات. على ويندوز محتاج Npcap driver معاه", []string{"winget", "install", "-e", "--id", "Insecure.Nmap", "--accept-source-agreements", "--accept-package-agreements"}, []string{"nmap"}},
	{"wireshark", "Wireshark", "security", "GPL-2.0", true, "تحليل حزم الشبكة", []string{"winget", "install", "-e", "--id", "WiresharkFoundation.Wireshark", "--accept-source-agreements", "--accept-package-agreements"}, []string{"wireshark"}},
	{"ghidra", "Ghidra", "security", "Apache-2.0", false, "تحليل عكسي دفاعي (من NSA، مجاني)", []string{"winget", "install", "-e", "--id", "NSA.Ghidra", "--accept-source-agreements", "--accept-package-agreements"}, []string{"ghidra"}},
	{"yara", "YARA", "security", "BSD-3", true, "قواعد كشف البرمجيات الخبيثة", []string{"winget", "install", "-e", "--id", "VirusTotal.YARA", "--accept-source-agreements", "--accept-package-agreements"}, []string{"yara"}},
	{"age", "age (تشفير ملفات)", "security", "BSD-3", false, "تشفير ملفات بسيط وحديث", []string{"winget", "install", "-e", "--id", "FilippoFedeli.age", "--accept-source-agreements", "--accept-package-agreements"}, []string{"age"}},
	{"ollama", "Ollama", "ai", "MIT", true, "موديلات AI محلية على جهازك", []string{"winget", "install", "-e", "--id", "Ollama.Ollama", "--accept-source-agreements", "--accept-package-agreements"}, []string{"ollama"}},
}

// linuxPM picks the package manager that exists on this Linux.
func linuxPM() string {
	for _, pm := range []string{"apt-get", "dnf", "pacman"} {
		if _, err := exec.LookPath(pm); err == nil {
			return pm
		}
	}
	return ""
}

// installArgv resolves the full command for the current OS.
func (e installerEntry) installArgv() ([]string, bool) {
	if runtime.GOOS == "windows" {
		if _, err := exec.LookPath("winget"); err != nil {
			return nil, false
		}
		return e.Windows, true
	}
	if runtime.GOOS == "linux" {
		pm := linuxPM()
		if pm == "" {
			return nil, false
		}
		argv := []string{pm}
		switch pm {
		case "apt-get":
			argv = append(argv, "install", "-y")
		case "dnf":
			argv = append(argv, "install", "-y")
		case "pacman":
			argv = append(argv, "-S", "--noconfirm")
		}
		argv = append(argv, e.Linux...)
		return argv, true
	}
	return nil, false
}

func (g *Gateway) registerInstallers(mux *http.ServeMux) {
	mux.HandleFunc("/api/installers", func(w http.ResponseWriter, r *http.Request) {
		type row struct {
			installerEntry
			Available bool   `json:"available"` // the OS has a working package manager
			Installed bool   `json:"installed"`
			Why       string `json:"why,omitempty"`
		}
		var out []row
		for _, e := range installerRegistry {
			r2 := row{installerEntry: e}
			_, r2.Available = e.installArgv()
			if !r2.Available {
				if runtime.GOOS == "windows" {
					r2.Why = "winget مش موجود (متاح من Microsoft Store كـApp Installer)"
				} else {
					r2.Why = "ملقيتش مدير حزم معروف على النظام ده"
				}
			}
			probe := e.Linux[0] // the binary name the install provides, same name on both OSes
			if e.ID == "python" {
				probe = "python3"
			}
			if _, err := exec.LookPath(probe); err == nil {
				r2.Installed = true
			}
			out = append(out, r2)
		}
		jsonOut(w, map[string]any{"installers": out})
	})
	mux.HandleFunc("/api/installers/run", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		for _, e := range installerRegistry {
			if e.ID != id {
				continue
			}
			argv, ok := e.installArgv()
			if !ok {
				writeErr(w, 400, "مفيش مدير حزم شغال على الجهاز ده")
				return
			}
			// Mo clicked the button: that click is the approval. Admin prompts
			// come from the OS itself (winget UAC / sudo), never hidden.
			cmd := hiddenCommand(argv[0], argv[1:]...)
			hideWindow(cmd)
			if err := cmd.Start(); err != nil {
				writeErr(w, 500, "التثبيت مبدأش: "+err.Error())
				return
			}
			jsonOut(w, map[string]string{"message": "التثبيت بدأ. ممكن النظام يطلب صلاحيات المدير، وتابع النتيجة من كارت العمليات."})
			return
		}
		writeErr(w, 404, "أداة غير معروفة")
	})
}
