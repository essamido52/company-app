package app

// Discovery: suggests providers/tools worth having, and scans the device read-only
// for AI tools and runtimes that exist but are not usable yet (e.g. a Python folder
// that is not on PATH). Nothing is installed or changed without an explicit button;
// the scan only reads known install locations.

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

type suggestion struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`   // "API مباشرة" or "تنزيل على الجهاز"
	Status string `json:"status"` // متظبط / موجود بدون مفتاح / مش متثبت / موجود على الجهاز مش مفعّل
	How    string `json:"how"`    // what to do, in plain words
}

// knownProviderTools are cloud API providers we can suggest (no local install).
func knownProviderTools() []struct{ id, name, signup, how string } {
	return []struct{ id, name, signup, how string }{
		{"openrouter", "OpenRouter", "https://openrouter.ai/settings/keys", "سجّل واعمل مفتاح والصقه في صفحة الموديلات"},
		{"google", "Google AI Studio (Gemini)", "https://aistudio.google.com/apikey", "اعمل API key مجاني والصقه هنا"},
		{"groq", "Groq", "https://console.groq.com/keys", "اعمل مفتاح والصقه هنا"},
		{"cerebras", "Cerebras", "https://cloud.cerebras.ai/", "اعمل مفتاح والصقه هنا"},
		{"mistral", "Mistral", "https://console.mistral.ai/", "فعّل الخطة المجانية واعمل مفتاح"},
		{"nvidia", "NVIDIA NIM", "https://build.nvidia.com/", "اعمل Get API Key من صفحة أي موديل"},
		{"huggingface", "Hugging Face", "https://huggingface.co/settings/tokens", "اعمل token بصلاحية Inference"},
		{"cloudflare", "Cloudflare Workers AI", "https://dash.cloudflare.com/sign-up", "هات account ID وAPI token"},
		{"puter", "Puter", "https://puter.com/", "هات auth token من puter.com/dashboard#account — الجسر المجاني شغال تلقائي"},
	}
}

// knownLocalTools are local gateways/runtimes we can detect or suggest installing.
func knownLocalTools() []struct {
	name    string
	base    string // non-empty = auto-detected gateway
	folders []string
	how     string
} {
	home, _ := os.UserHomeDir()
	var localAppData, programFiles, programFiles86 string
	if runtime.GOOS == "windows" {
		localAppData = os.Getenv("LOCALAPPDATA")
		programFiles = os.Getenv("ProgramFiles")
		programFiles86 = os.Getenv("ProgramFiles(x86)")
	}
	return []struct {
		name    string
		base    string
		folders []string
		how     string
	}{
		{"9Router", "http://localhost:20128/v1", []string{filepath.Join(home, ".9router"), filepath.Join(home, ".config", "9router")}, "نزّل 9Router وشغّله والبرنامج بيكتشفه تلقائي"},
		{"Ollama", "http://localhost:11434/v1", []string{filepath.Join(home, ".ollama"), filepath.Join(localAppData, "Programs", "Ollama")}, "نزّل Ollama وشغّله والبرنامج بيكتشفه تلقائي"},
		{"LM Studio", "http://localhost:1234/v1", []string{filepath.Join(home, ".lmstudio"), filepath.Join(localAppData, "Programs", "LM Studio")}, "نزّل LM Studio وفعّل السيرفر المحلي"},
		{"llama.cpp", "http://localhost:8080/v1", []string{filepath.Join(home, "llama.cpp")}, "شغّل llama-server والبرنامج بيكتشفه"},
		{"OpenCode", "", []string{filepath.Join(home, ".config", "opencode"), filepath.Join(home, ".opencode")}, "لو متثبت البرنامج بيستورد مفاتيحه وموديلاته تلقائي"},
		{"Python", "", []string{filepath.Join(localAppData, "Programs", "Python"), filepath.Join(programFiles, "Python311"), filepath.Join(programFiles, "Python312"), filepath.Join(programFiles, "Python313"), "/usr/bin", "/usr/local/bin"}, "لو الفولدر موجود بس مش شغال، ضيفه للـ PATH"},
		{"Node.js", "", []string{filepath.Join(programFiles, "nodejs"), "/usr/bin", "/usr/local/bin"}, "لو الفولدر موجود بس مش شغال، ضيفه للـ PATH"},
		{"Git", "", []string{filepath.Join(programFiles, "Git"), "/usr/bin"}, "لو الفولدر موجود بس مش شغال، ضيفه للـ PATH"},
		{"Docker", "", []string{filepath.Join(programFiles, "Docker"), "/usr/bin"}, "نزّل Docker Desktop وشغّله"},
		{"VS Code", "", []string{filepath.Join(localAppData, "Programs", "Microsoft VS Code"), filepath.Join(programFiles86, "Microsoft VS Code"), "/usr/share/code"}, "نزّله من code.visualstudio.com"},
	}
}

// localToolExe is the executable name we look for when detecting a local tool.
func localToolExe(name string) string {
	exe := strings.ToLower(strings.ReplaceAll(name, ".", ""))
	switch name {
	case "Node.js":
		exe = "node"
	case "VS Code":
		exe = "code"
	case "Docker":
		exe = "docker"
	case "Git":
		exe = "git"
	case "Python":
		exe = "python"
	case "Ollama":
		exe = "ollama"
	}
	return exe
}

func onPATH(exe string) bool {
	_, err := exec.LookPath(exe)
	return err == nil
}

func folderHasExe(folder, exe string) bool {
	if folder == "" {
		return false
	}
	for _, name := range []string{exe, exe + ".exe"} {
		if st, err := os.Stat(filepath.Join(folder, name)); err == nil && !st.IsDir() {
			return true
		}
		// Python store layout: folder/Python313/python.exe
		matches, _ := filepath.Glob(filepath.Join(folder, "*", name))
		for _, m := range matches {
			if st, err := os.Stat(m); err == nil && !st.IsDir() {
				return true
			}
		}
	}
	return false
}

// suggestions builds the discovery report: every known provider and local tool,
// with its current status and the exact next step. Read-only.
func (g *Gateway) suggestions() []suggestion {
	g.mu.Lock()
	provs := append([]Provider(nil), g.Providers...)
	accs := append([]Account(nil), g.Accounts...)
	g.mu.Unlock()
	out := []suggestion{}
	for _, kp := range knownProviderTools() {
		s := suggestion{Name: kp.name, Kind: "API مباشرة", How: kp.how}
		enabled := false
		hasAcc := false
		for _, p := range provs {
			if p.ID == kp.id {
				enabled = p.Enabled
			}
		}
		for _, a := range accs {
			if a.Provider == kp.id && a.Enabled {
				hasAcc = true
			}
		}
		switch {
		case enabled && hasAcc:
			s.Status = "متظبط"
		case enabled:
			s.Status = "موجود في القائمة — ضيف مفتاح"
		default:
			s.Status = "مش متظبط"
		}
		out = append(out, s)
	}
	for _, lt := range knownLocalTools() {
		s := suggestion{Name: lt.name, Kind: "تنزيل على الجهاز", How: lt.how}
		foundAcc := false
		if lt.base != "" {
			for _, a := range accs {
				if a.Extra["base_url"] == lt.base && a.Enabled {
					foundAcc = true
				}
			}
		}
		switch {
		case lt.name == "OpenCode":
			// from the stored inventory, with the time of the scan that recorded it
			n, gone, at := g.inventoryPresent("opencode-config")
			switch {
			case at == "":
				s.Status = "لسه ماحصلش فحص للجهاز"
			case n > 0:
				s.Status = fmt.Sprintf("موجود: %d ملف إعدادات (آخر فحص %s)", n, at)
			case gone > 0:
				s.Status = "اتشال من الجهاز (آخر فحص " + at + ")"
			default:
				s.Status = "مش موجود (آخر فحص " + at + ")"
			}
		case foundAcc:
			s.Status = "متظبط وبيتكتشف تلقائي"
		default:
			// installed-ness comes from the stored inventory, with the time of the scan
			// that recorded it. "Installed" never means running.
			it, ok := g.inventoryItem("local-tool", lt.name)
			at := g.inventoryLastScan()
			switch {
			case at == "":
				s.Status = "لسه ماحصلش فحص للجهاز"
			case !ok:
				s.Status = "مش متثبت (آخر فحص " + at + ")"
			case it.State != "present":
				s.Status = "كان متثبت واتشال (آخر ظهور " + it.LastSeen + ")"
			case it.Detail == "PATH":
				s.Status = "متثبت على PATH (آخر فحص " + at + "، ماجربتش أشغّله)"
			default:
				s.Status = "متثبت في " + it.Detail + " بس مش على PATH (آخر فحص " + at + ")"
			}
		}
		out = append(out, s)
	}
	// catalog extensions (refreshed periodically from the repo; ideas included)
	seen := map[string]bool{}
	for _, s2 := range out {
		seen[s2.Name] = true
	}
	out = append(out, g.catalogSuggestions(seen)...)
	return out
}

func (g *Gateway) registerDiscovery(mux *http.ServeMux) {
	mux.HandleFunc("/api/suggest", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]any{"items": g.suggestions()})
	})
}
