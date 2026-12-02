package app

// One-click diagnostic report: everything we need to see what the app is doing on the
// user's machine, in one downloadable file. Secrets are never included: accounts are
// masked by the status handler, MCP env values are scrubbed by /api/tools, and the
// log tails pass through a redactor for anything key-shaped.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Redaction uses the keyLike patterns from router.go: anything key-shaped in a log tail
// is replaced before it can reach the report.

// tailLines returns the last n lines of a file, redacted.
func tailLines(path string, n int) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return []string{"(الملف لسه مش موجود: " + filepath.Base(path) + ")"}
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, redact(l))
	}
	return out
}

func (g *Gateway) handleDiag(w http.ResponseWriter, r *http.Request) {
	// pull the live JSON of our own endpoints through the real handler, so the report
	// shows exactly what the UI shows
	// A section is ALWAYS present: data, or {"error": "..."} saying why it could not load.
	// The request must carry a local Host or the app's own guard answers 403.
	h := g.Handler()
	get := func(path string) (out any) {
		defer func() {
			if r := recover(); r != nil {
				out = map[string]string{"error": fmt.Sprint("panic: ", r)}
			}
		}()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", path, nil)
		req.Host = listenAddr
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			return map[string]string{"error": fmt.Sprintf("%s answered HTTP %d: %s", path, rec.Code, strings.TrimSpace(rec.Body.String()))}
		}
		var v any
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || v == nil {
			return map[string]string{"error": path + " returned no readable JSON"}
		}
		return v
	}
	g.mu.Lock()
	lastApply, lastApplyAt := g.lastApply, g.lastApplyAt
	g.mu.Unlock()
	report := map[string]any{
		"generated_at": time.Now().Format(time.RFC3339),
		"version":      Version,
		"gateway":      "http://" + listenAddr + "/v1",
		"last_apply":   lastApply,
		"last_apply_at": func() string {
			if lastApplyAt.IsZero() {
				return ""
			}
			return lastApplyAt.Format(time.RFC3339)
		}(),
		"status":      get("/api/status"),
		"env":         get("/api/env"),
		"tools":       get("/api/tools"),
		"ops":         get("/api/ops"),
		"update":      get("/api/update/check"),
		"update_log":  tailLines(filepath.Join(g.P.Logs(), "update.log"), 200),
		"restart_log": tailLines(filepath.Join(g.P.Logs(), "restart.log"), 200),
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=companyapp-diag-%s.json", time.Now().Format("20060102-150405")))
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(report)
}
