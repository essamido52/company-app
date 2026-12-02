package app

import (
	"net/http"
	"path/filepath"
	"regexp"
	"time"
)

var sandboxImages = map[string]string{
	"go": "golang:1.22", "python": "python:3.12-slim", "node": "node:20-slim",
}

// SandboxRun runs a command for a project inside Docker (no network, limited memory)
// when Docker is up; otherwise it runs on the host and says so. Returns output, mode, error.
func SandboxRun(projectDir, lang string, timeout time.Duration, name string, args ...string) (string, string, error) {
	img, ok := sandboxImages[lang]
	if ok {
		if v, up := probe("docker", "info", "--format", "{{.ServerVersion}}"); up && v != "" {
			abs, _ := filepath.Abs(projectDir)
			dargs := append([]string{"run", "--rm", "--network", "none", "--memory", "1g", "--cpus", "2",
				"-v", abs + ":/work", "-w", "/work", img, name}, args...)
			out, err, _ := run(projectDir, timeout, "docker", dargs...)
			return out, "docker", err
		}
	}
	out, err, found := run(projectDir, timeout, name, args...)
	if !found {
		return "الأداة " + name + " مش موجودة على الجهاز", "none", errNotFound
	}
	return out, "host", err
}

type sandboxErr string

func (e sandboxErr) Error() string { return string(e) }

const errNotFound = sandboxErr("tool not found")

var langRe = regexp.MustCompile(`^(go|python|node)$`)

// handleGates runs the real gates on a project folder and returns the results.
func (g *Gateway) handleGates(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("project")
	if !projectNameRe.MatchString(p) {
		writeErr(w, 400, "اسم المشروع غير سليم")
		return
	}
	rs, err := RunGates(filepath.Join(g.P.Root, "projects", p))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	jsonOut(w, map[string]any{"gates": rs, "passed": PassedIDs(rs)})
}

func (g *Gateway) handleLedger(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("project")
	if !projectNameRe.MatchString(p) || g.Mem == nil {
		writeErr(w, 400, "مشروع غير سليم أو الذاكرة مش شغالة")
		return
	}
	l, err := g.Mem.Ledger(p)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	jsonOut(w, l)
}
