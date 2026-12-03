package app

// handoff8 features: run estimation, night mode, daily report, encrypted local
// backup, error-log search, and the writer/attacker debate hook.

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ---- run estimation: remaining tasks x observed averages ----

// estimateRun reports remaining plan items and a rough request/time estimate
// from observed usage so far. Returns Arabic display lines.
func (g *Gateway) estimateRun(project string) string {
	if g.Mem == nil {
		return ""
	}
	_, total, err := g.Mem.Progress(project)
	if err != nil || total == 0 {
		return ""
	}
	done, _, _ := g.Mem.Progress(project)
	_ = done
	items, err := g.Mem.Skipped(project)
	_ = items
	accepted, _, _ := g.Mem.Progress(project)
	remaining := total - accepted
	g.mu.Lock()
	reqs := 0
	for _, n := range g.usage {
		reqs += n
	}
	g.mu.Unlock()
	perItem := 1
	if accepted > 0 {
		perItem = reqs/accepted + 1
	}
	est := remaining * perItem
	return fmt.Sprintf("فاضل %d نقطة من %d. تقدير تقريبي: حوالي %d طلب (بناءً على اللي اتعمل لحد دلوقتي). الوقت بيعتمد على سرعة الموديلات المتاحة.", remaining, total, est)
}

// ---- night mode: run only inside a daily window ----

// inNightWindow reports whether now is inside the [start,end] window (HH:MM).
// Windows crossing midnight are supported.
func inNightWindow(now time.Time, start, end string) bool {
	sh, sm, eh, em := 0, 0, 0, 0
	if _, err := fmt.Sscanf(start, "%d:%d", &sh, &sm); err != nil {
		return true
	}
	if _, err := fmt.Sscanf(end, "%d:%d", &eh, &em); err != nil {
		return true
	}
	mins := now.Hour()*60 + now.Minute()
	s, e := sh*60+sm, eh*60+em
	if s == e {
		return true
	}
	if s < e {
		return mins >= s && mins < e
	}
	return mins >= s || mins < e // crosses midnight
}

// nightPaused reports whether night mode is on and now is outside the window.
func (g *Gateway) nightPaused() bool {
	st := g.getSettings()
	if !st.NightMode {
		return false
	}
	return !inNightWindow(g.now(), st.NightStart, st.NightEnd)
}

// ---- daily report: one small markdown per day ----

// writeDailyReport writes data/reports/YYYY-MM-DD.md with today's usage,
// progress and errors from the log. Returns the path.
func (g *Gateway) writeDailyReport(project string) string {
	g.mu.Lock()
	usage := map[string]int{}
	for k, v := range g.usage {
		usage[k] = v
	}
	g.mu.Unlock()
	var b strings.Builder
	day := g.now().Format("2006-01-02")
	b.WriteString("# تقرير يوم " + day + "\n\n")
	if g.Mem != nil && project != "" {
		if accepted, total, err := g.Mem.Progress(project); err == nil {
			fmt.Fprintf(&b, "- التقدم: %d من %d نقطة\n", accepted, total)
		}
	}
	total := 0
	for _, n := range usage {
		total += n
	}
	fmt.Fprintf(&b, "- الطلبات المنفذة: %d\n", total)
	b.WriteString("\n## الطلبات حسب المزود/الموديل\n")
	for k, n := range usage {
		fmt.Fprintf(&b, "- %s: %d\n", k, n)
	}
	if errs := g.searchErrorLog(""); len(errs) > 0 {
		b.WriteString("\n## أخطاء النهاردة\n")
		for _, e := range errs {
			b.WriteString("- " + trunc(e, 160) + "\n")
		}
	}
	dir := filepath.Join(g.P.Data(), "reports")
	os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, day+".md")
	os.WriteFile(p, []byte(b.String()), 0o644)
	return p
}

// ---- error-log search (before asking a model) ----

// searchErrorLog scans today's gateway log for lines matching query. Empty
// query returns today's error lines.
func (g *Gateway) searchErrorLog(query string) []string {
	var out []string
	files, _ := filepath.Glob(filepath.Join(g.P.Logs(), "*.jsonl"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			if line == "" {
				continue
			}
			if query == "" {
				if strings.Contains(line, "error") || strings.Contains(line, "خطأ") {
					out = append(out, line)
				}
			} else if strings.Contains(line, query) {
				out = append(out, line)
			}
			if len(out) >= 20 {
				return out
			}
		}
	}
	return out
}

// ---- encrypted local backup ----

// backupConfig zips config (accounts.enc is already encrypted at rest) plus
// settings into data/backups/backup-YYYYMMDD.zip. Nothing leaves the device.
func (g *Gateway) backupConfig() (string, error) {
	dir := filepath.Join(g.P.Data(), "backups")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	p := filepath.Join(dir, "backup-"+g.now().Format("2006-01-02")+".zip")
	f, err := os.Create(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	defer zw.Close()
	for _, src := range []string{g.P.Providers(), g.P.Tiers(), g.P.Accounts(), g.P.Settings(),
		filepath.Join(g.P.Root, "config", "rules", "core-rules.md")} {
		b, err := os.ReadFile(src)
		if err != nil {
			continue
		}
		w, err := zw.Create(filepath.Base(src))
		if err != nil {
			return "", err
		}
		w.Write(b)
	}
	return p, nil
}

var _ = io.EOF

// dailyHousekeeping runs at most once per day from the update tick: the daily
// report and the encrypted local backup (only when enabled in settings).
func (g *Gateway) dailyHousekeeping() {
	g.mu.Lock()
	day := g.now().Format("2006-01-02")
	if g.lastHousekeep == day {
		g.mu.Unlock()
		return
	}
	g.lastHousekeep = day
	st := g.settings
	g.mu.Unlock()
	if st.DailyReport {
		g.writeDailyReport("")
	}
	if st.AutoBackup {
		if p, err := g.backupConfig(); err == nil {
			g.updateLog("backup written: " + p)
		}
	}
}
