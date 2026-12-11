package app

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

type EnvItem struct {
	Name    string `json:"name"`
	Found   bool   `json:"found"`
	Version string `json:"version,omitempty"`
	Note    string `json:"note,omitempty"`
	Action  string `json:"action,omitempty"` // a fix the UI offers as a button, see EnvAction
}

func probe(name string, args ...string) (string, bool) {
	if _, err := exec.LookPath(name); err != nil {
		return "", false
	}
	out, err, _ := run(".", 15*time.Second, name, args...)
	if err != nil { // the binary exists but does not actually run (a store stub, a dead daemon)
		return "", false
	}
	return strings.TrimSpace(strings.SplitN(out, "\n", 2)[0]), true
}

// CheckEnv looks for the tools the program uses and says in Arabic what is missing.
func CheckEnv() []EnvItem {
	var out []EnvItem
	add := func(label, miss string, bin string, args ...string) {
		v, ok := probe(bin, args...)
		it := EnvItem{Name: label, Found: ok, Version: v}
		if !ok {
			it.Note = miss
		}
		out = append(out, it)
	}
	add("Git", "مش منصب: مطلوب للنسخ والرجوع لأي نقطة", "git", "--version")
	add("Node.js", "مش منصب: مطلوب لمشاريع JavaScript/TypeScript", "node", "--version")
	add("Python", "مش منصب", "python", "--version")
	add("Docker", "مش منصب أو مش شغال: هيتشغل الفحص على الجهاز بتحذير", "docker", "version", "--format", "{{.Server.Version}}")
	for i := range out {
		if out[i].Name == "Python" && !out[i].Found && runtime.GOOS == "windows" {
			out[i].Note, out[i].Action = "مش منصب: دوس الزرار والبرنامج ينزله في الخلفية", "python-install"
		}
	}
	if v, ok := probe("docker", "info", "--format", "{{.ServerVersion}}"); ok && v != "" && !strings.Contains(strings.ToLower(v), "error") {
		for i := range out {
			if out[i].Name == "Docker" {
				out[i].Version, out[i].Found, out[i].Note = v, true, ""
			}
		}
	} else {
		for i := range out {
			if out[i].Name == "Docker" && !out[i].Found {
				if _, err := exec.LookPath("docker"); err == nil {
					out[i].Note = "منصب بس مش شغال"
					if runtime.GOOS == "windows" {
						out[i].Note, out[i].Action = "منصب بس مش شغال: دوس الزرار والبرنامج يشغّله", "docker-start"
					}
				}
			}
		}
	}
	add("WSL", "مش منصب", "wsl", "--status")
	return out
}

// EnvAction runs a fix the hardware card offers as a button: install Python or start
// Docker. Both run detached in the background; CheckEnv picks the result up on its own.
func EnvAction(name string) (string, error) {
	switch name {
	case "python-install":
		if runtime.GOOS != "windows" {
			return "تنصيب Python التلقائي متاح على ويندوز بس دلوقتي. نزله من python.org", nil
		}
		if _, err := exec.LookPath("winget"); err != nil {
			return "", fmt.Errorf("winget مش موجود على الجهاز ده، نزل Python من python.org")
		}
		cmd := hiddenCommand("winget", "install", "-e", "--id", "Python.Python.3.12",
			"--accept-source-agreements", "--accept-package-agreements", "--silent", "--disable-interactivity")
		if err := cmd.Start(); err != nil {
			return "", err
		}
		return "بنزّل Python 3.12 في الخلفية. أول ما يخلص هيظهر هنا لوحده", nil
	case "docker-start":
		if runtime.GOOS != "windows" {
			return "تشغيل Docker التلقائي متاح على ويندوز بس دلوقتي", nil
		}
		p := os.Getenv("ProgramFiles") + `\Docker\Docker\Docker Desktop.exe`
		if _, err := os.Stat(p); err != nil {
			return "", fmt.Errorf("مش لاقي Docker Desktop في المكان المعتاد، شغّله من قائمة Start")
		}
		if err := hiddenCommand("cmd", "/c", "start", "", p).Start(); err != nil {
			return "", err
		}
		return "بشغّل Docker Desktop، بياخد دقيقة يجهز وهيظهر هنا لوحده", nil
	}
	return "", fmt.Errorf("إجراء مش معروف: %s", name)
}
