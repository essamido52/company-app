package app

// Automatic cache and temp cleanup: the app keeps its own house without a click.
// On start and every 6 hours it removes stale update leftovers, dead temp dirs from
// benchmarks and clean-copy gates, and overgrown logs, then reports exactly what it
// removed on the Operations card. It never touches projects, config, accounts, or the
// error/lesson files.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type cleanupResult struct {
	Files int      `json:"files"`
	Bytes int64    `json:"bytes"`
	Notes []string `json:"notes,omitempty"`
	At    string   `json:"at"`
}

// cleanupPass removes stale temp files and returns what it removed. Boundaries: only
// well-known temp shapes we create ourselves, and only past their grace age.
func (g *Gateway) cleanupPass() cleanupResult {
	res := cleanupResult{At: g.now().Format("15:04")}
	rm := func(path string) {
		if st, err := os.Stat(path); err == nil {
			if os.RemoveAll(path) == nil {
				res.Files++
				res.Bytes += st.Size()
			}
		}
	}

	// 1) update leftovers next to the exe: a dead .new download (>1h) and an old
	// quarantined .bad (>7d). The .prev rollback backup is never touched.
	if exe, err := exePathFn(); err == nil {
		for _, staged := range []string{exe + ".new", filepath.Join(filepath.Dir(exe), updateTmpName(filepath.Base(exe)))} {
			if st, err := os.Stat(staged); err == nil && time.Since(st.ModTime()) > time.Hour {
				rm(staged)
				res.Notes = append(res.Notes, "بقايا تحميل تحديث قديم")
			}
		}
		if st, err := os.Stat(exe + ".bad"); err == nil && time.Since(st.ModTime()) > 7*24*time.Hour {
			rm(exe + ".bad")
			res.Notes = append(res.Notes, "نسخة معزولة قديمة")
		}
	}

	// 2) our own temp dirs in the system temp: bench projects and clean-copy gates (>1d)
	tmp := os.TempDir()
	if ents, err := os.ReadDir(tmp); err == nil {
		cleaned := 0
		for _, e := range ents {
			if !e.IsDir() || !(strings.HasPrefix(e.Name(), "bench-") || strings.HasPrefix(e.Name(), "cleancopy-")) {
				continue
			}
			if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > 24*time.Hour {
				rm(filepath.Join(tmp, e.Name()))
				cleaned++
			}
		}
		if cleaned > 0 {
			res.Notes = append(res.Notes, fmt.Sprintf("%d مجلد مؤقت من الاختبارات", cleaned))
		}
	}

	// 3) stray *.tmp files in the data dir (>1d); nothing with user data matches this
	if ents, err := os.ReadDir(g.P.Data()); err == nil {
		for _, e := range ents {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".tmp") {
				continue
			}
			if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > 24*time.Hour {
				rm(filepath.Join(g.P.Data(), e.Name()))
				res.Notes = append(res.Notes, "ملفات .tmp قديمة")
			}
		}
	}

	// 3b) built-in self-test projects are demos: once finished (or abandoned for an hour) they
	// move to data/archive instead of sitting in projects/ across versions. Moved, never deleted.
	if ents, err := os.ReadDir(filepath.Join(g.P.Root, "projects")); err == nil {
		moved := 0
		for _, e := range ents {
			if !e.IsDir() || !strings.HasPrefix(e.Name(), "selftest-") {
				continue
			}
			if g.Eng != nil && g.Eng.State(e.Name()).Status == "running" {
				continue
			}
			if fi, err := e.Info(); err != nil || time.Since(fi.ModTime()) < time.Hour {
				continue
			}
			dst := filepath.Join(g.P.Data(), "archive")
			os.MkdirAll(dst, 0o755)
			if os.Rename(filepath.Join(g.P.Root, "projects", e.Name()), filepath.Join(dst, e.Name())) == nil {
				moved++
			}
		}
		if moved > 0 {
			res.Notes = append(res.Notes, fmt.Sprintf("%d مشروع تجربة قديم اتنقل لـ data/archive (مش اتمسح)", moved))
		}
	}

	// 4) log hygiene: update.log tail + the existing 7-day request-log prune
	keepTail(filepath.Join(g.P.Logs(), "update.log"), 256*1024, 64*1024)
	g.pruneLogs()

	g.mu.Lock()
	g.lastCleanup = res
	g.mu.Unlock()
	return res
}

// cleanupLoop runs the janitor on start (after the app settles) and every 6 hours.
func (g *Gateway) cleanupLoop() {
	time.Sleep(30 * time.Second)
	for {
		g.cleanupPass()
		time.Sleep(6 * time.Hour)
	}
}

// mbString renders a byte count the way the dashboard does.
func mbString(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f جيجا", float64(b)/float64(uint64(1)<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f ميجا", float64(b)/float64(uint64(1)<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.0f كيلو", float64(b)/float64(uint64(1)<<10))
	default:
		return fmt.Sprintf("%d بايت", b)
	}
}
