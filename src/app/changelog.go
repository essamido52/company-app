package app

// C27: a changelog built from the real run logs. Every line comes from a run
// that happened, with its date, command and exit code.

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type scRunEntry struct {
	At      time.Time `json:"at"`
	Command string    `json:"command"`
	Dir     string    `json:"dir"`
	Exit    int       `json:"exit"`
	File    string    `json:"file"`
}

// scParseRunLog reads the header of one run log.
func scParseRunLog(path string) (scRunEntry, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return scRunEntry{}, false
	}
	e := scRunEntry{File: filepath.Base(path)}
	for i, ln := range strings.Split(string(b), "\n") {
		if i > 8 {
			break
		}
		ln = strings.TrimSpace(ln)
		switch {
		case strings.HasPrefix(ln, "# run "):
			if t, err := time.Parse(time.RFC3339, strings.TrimSpace(strings.TrimPrefix(ln, "# run "))); err == nil {
				e.At = t
			}
		case strings.HasPrefix(ln, "# command: "):
			e.Command = strings.TrimSpace(strings.TrimPrefix(ln, "# command: "))
		case strings.HasPrefix(ln, "# dir: "):
			e.Dir = strings.TrimSpace(strings.TrimPrefix(ln, "# dir: "))
		case strings.HasPrefix(ln, "# exit: "):
			v := strings.TrimSpace(strings.TrimPrefix(ln, "# exit: "))
			n := 0
			neg := false
			bad := false
			for _, c := range v {
				switch {
				case c == '-' && n == 0 && !neg:
					neg = true
				case c >= '0' && c <= '9':
					n = n*10 + int(c-'0')
				default:
					bad = true
				}
			}
			if bad {
				n = 0
			}
			if neg {
				n = -n
			}
			e.Exit = n
		}
	}
	if e.At.IsZero() {
		if st, err := os.Stat(path); err == nil {
			e.At = st.ModTime()
		}
	}
	return e, true
}

// scChangelog collects run entries, newest first, optionally for one project.
func scChangelog(logDir, project string, limit int) []scRunEntry {
	ents, err := os.ReadDir(logDir)
	if err != nil {
		return nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var out []scRunEntry
	for i := len(ents) - 1; i >= 0 && len(out) < limit; i-- {
		e := ents[i]
		if e.IsDir() || !strings.HasPrefix(e.Name(), "run-") || !strings.HasSuffix(e.Name(), ".log") {
			continue
		}
		entry, ok := scParseRunLog(filepath.Join(logDir, e.Name()))
		if !ok {
			continue
		}
		if project != "" && !strings.Contains(filepath.ToSlash(entry.Dir), "/projects/"+project) {
			continue
		}
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

// scChangelogMarkdown renders the entries as a readable markdown changelog.
func scChangelogMarkdown(entries []scRunEntry) string {
	if len(entries) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("# سجل التغييرات\n\n")
	sb.WriteString("مبني من سجل التشغيل الحقيقي، كل سطر أمر اتنفذ فعلا.\n\n")
	lastDay := ""
	for _, e := range entries {
		day := e.At.Format("2006-01-02")
		if day != lastDay {
			sb.WriteString("## " + day + "\n\n")
			lastDay = day
		}
		state := "نجح"
		if e.Exit != 0 {
			state = "فشل بكود " + scItoa(e.Exit)
		}
		sb.WriteString("- " + e.At.Format("15:04") + " `" + e.Command + "` (" + state + ")\n")
	}
	return sb.String()
}

func (g *Gateway) handleChangelog(w http.ResponseWriter, r *http.Request) {
	proj := r.URL.Query().Get("project")
	if proj != "" && !scValidProject(proj) {
		writeErr(w, 400, "اسم المشروع غير سليم")
		return
	}
	entries := scChangelog(g.P.Logs(), proj, 50)
	out := map[string]any{"count": len(entries), "entries": entries, "markdown": scChangelogMarkdown(entries)}
	if len(entries) == 0 {
		out["hint"] = "مفيش أوامر متسجلة لسه. أول ما تشغل أمر من المشروع هيتكتب هنا."
	}
	jsonOut(w, out)
}
