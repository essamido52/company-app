package app

// C2: a unified diff between the file before and after every edit, plus undo of
// the last edit for each file. The diff is real (LCS line diff), not a summary.

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

type scDiffLine struct {
	Kind byte // ' ' context, '-' removed, '+' added
	Text string
}

// scSplitLines splits text into lines, dropping the final empty piece.
func scSplitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// scLCSDiff is a plain LCS line diff. Very large inputs fall back to
// delete-all/add-all so memory stays bounded.
func scLCSDiff(a, b []string) []scDiffLine {
	if len(a)*len(b) > 4_000_000 {
		out := make([]scDiffLine, 0, len(a)+len(b))
		for _, l := range a {
			out = append(out, scDiffLine{'-', l})
		}
		for _, l := range b {
			out = append(out, scDiffLine{'+', l})
		}
		return out
	}
	n, m := len(a), len(b)
	dp := make([][]int32, n+1)
	for i := range dp {
		dp[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	out := make([]scDiffLine, 0, n+m)
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			out = append(out, scDiffLine{' ', a[i]})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			out = append(out, scDiffLine{'-', a[i]})
			i++
		default:
			out = append(out, scDiffLine{'+', b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		out = append(out, scDiffLine{'-', a[i]})
	}
	for ; j < m; j++ {
		out = append(out, scDiffLine{'+', b[j]})
	}
	return out
}

// scUnifiedDiff builds the standard unified diff text with the given context.
func scUnifiedDiff(name, before, after string, ctx int) string {
	if before == after {
		return ""
	}
	if ctx < 0 {
		ctx = 0
	}
	ops := scLCSDiff(scSplitLines(before), scSplitLines(after))
	var changed []int
	for i, op := range ops {
		if op.Kind != ' ' {
			changed = append(changed, i)
		}
	}
	if len(changed) == 0 {
		return ""
	}
	clamp := func(v, lo, hi int) int {
		if v < lo {
			return lo
		}
		if v > hi {
			return hi
		}
		return v
	}
	type span struct{ from, to int }
	var spans []span
	start := clamp(changed[0]-ctx, 0, len(ops))
	end := clamp(changed[0]+ctx+1, 0, len(ops))
	for _, idx := range changed[1:] {
		if idx-ctx <= end {
			end = clamp(idx+ctx+1, 0, len(ops))
			continue
		}
		spans = append(spans, span{start, end})
		start = clamp(idx-ctx, 0, len(ops))
		end = clamp(idx+ctx+1, 0, len(ops))
	}
	spans = append(spans, span{start, end})

	var sb strings.Builder
	fmt.Fprintf(&sb, "--- a/%s\n+++ b/%s\n", name, name)
	oldLine, newLine, pos := 1, 1, 0
	for _, sp := range spans {
		for pos < sp.from {
			if ops[pos].Kind != '+' {
				oldLine++
			}
			if ops[pos].Kind != '-' {
				newLine++
			}
			pos++
		}
		oldStart, newStart := oldLine, newLine
		oldCount, newCount := 0, 0
		var body strings.Builder
		for ; pos < sp.to; pos++ {
			op := ops[pos]
			body.WriteByte(op.Kind)
			body.WriteString(op.Text)
			body.WriteByte('\n')
			if op.Kind != '+' {
				oldCount++
			}
			if op.Kind != '-' {
				newCount++
			}
		}
		fmt.Fprintf(&sb, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
		sb.WriteString(body.String())
		oldLine += oldCount
		newLine += newCount
	}
	return sb.String()
}

// scDiffCounts returns added and removed line counts.
func scDiffCounts(diff string) (added, removed int) {
	for _, ln := range strings.Split(diff, "\n") {
		if strings.HasPrefix(ln, "+++") || strings.HasPrefix(ln, "---") {
			continue
		}
		switch {
		case strings.HasPrefix(ln, "+"):
			added++
		case strings.HasPrefix(ln, "-"):
			removed++
		}
	}
	return added, removed
}

type scEditRecord struct {
	Project string    `json:"project"`
	Path    string    `json:"path"`
	Before  string    `json:"-"`
	Diff    string    `json:"diff"`
	At      time.Time `json:"at"`
}

var scEditLog = struct {
	mu     sync.Mutex
	byFile map[string][]scEditRecord
}{byFile: map[string][]scEditRecord{}}

func scEditKey(project, path string) string { return project + "\x00" + path }

// scDiffRemember stores the previous content so the edit can be undone.
func scDiffRemember(project, path, before, diff string, at time.Time) {
	scEditLog.mu.Lock()
	defer scEditLog.mu.Unlock()
	k := scEditKey(project, path)
	recs := append(scEditLog.byFile[k], scEditRecord{Project: project, Path: path, Before: before, Diff: diff, At: at})
	if len(recs) > 20 {
		recs = recs[len(recs)-20:]
	}
	scEditLog.byFile[k] = recs
}

// scDiffHistory lists the remembered edits of a project, newest first.
func scDiffHistory(project string) []scEditRecord {
	scEditLog.mu.Lock()
	defer scEditLog.mu.Unlock()
	var out []scEditRecord
	for k, recs := range scEditLog.byFile {
		if !strings.HasPrefix(k, project+"\x00") {
			continue
		}
		for i := len(recs) - 1; i >= 0; i-- {
			out = append(out, recs[i])
		}
	}
	return out
}

// scDiffUndo restores the content before the last edit of one file.
func scDiffUndo(g *Gateway, project, path string) (string, error) {
	dir, err := scProjectDir(g, project)
	if err != nil {
		return "", err
	}
	full, err := scSafeRel(dir, path)
	if err != nil {
		return "", err
	}
	scEditLog.mu.Lock()
	k := scEditKey(project, path)
	recs := scEditLog.byFile[k]
	if len(recs) == 0 {
		scEditLog.mu.Unlock()
		return "", errors.New("مفيش تعديل متسجل للملف ده، مفيش حاجة أرجعها")
	}
	last := recs[len(recs)-1]
	scEditLog.byFile[k] = recs[:len(recs)-1]
	scEditLog.mu.Unlock()
	if err := scWriteAtomic(full, []byte(last.Before), 0o644); err != nil {
		return "", err
	}
	return fmt.Sprintf("رجعت %s للحالة اللي قبل تعديل %s", path, last.At.Format("15:04:05")), nil
}

func (g *Gateway) handleDiffPreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	var in struct {
		Project string `json:"project"`
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	dir, err := scProjectDir(g, in.Project)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	full, err := scSafeRel(dir, in.Path)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	before := ""
	if b, err := os.ReadFile(full); err == nil {
		before = string(b)
	}
	diff := scUnifiedDiff(in.Path, before, in.Content, 3)
	added, removed := scDiffCounts(diff)
	jsonOut(w, map[string]any{"path": in.Path, "diff": diff, "added": added, "removed": removed, "changed": diff != ""})
}

func (g *Gateway) handleDiffApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	var in struct {
		Project string `json:"project"`
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	dir, err := scProjectDir(g, in.Project)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	full, err := scSafeRel(dir, in.Path)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	before := ""
	if b, err := os.ReadFile(full); err == nil {
		before = string(b)
	}
	// the editor sends what its textarea holds, which is LF even for a CRLF file. Keep the
	// file's own endings so a small edit stays a small diff.
	content := in.Content
	if strings.Contains(before, "\r\n") && !strings.Contains(content, "\r\n") {
		content = strings.ReplaceAll(content, "\n", "\r\n")
	}
	diff := scUnifiedDiff(in.Path, before, content, 3)
	if diff == "" {
		jsonOut(w, map[string]any{"ok": true, "changed": false, "message": "الملف زي ما هو، مفيش تغيير", "diff": ""})
		return
	}
	if err := scWriteAtomic(full, []byte(content), 0o644); err != nil {
		writeErr(w, 400, "مقدرتش أكتب الملف: "+err.Error())
		return
	}
	scDiffRemember(in.Project, in.Path, before, diff, g.now())
	added, removed := scDiffCounts(diff)
	jsonOut(w, map[string]any{"ok": true, "changed": true, "diff": diff, "added": added, "removed": removed, "undo_available": true})
}

func (g *Gateway) handleDiffUndo(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	var in struct {
		Project string `json:"project"`
		Path    string `json:"path"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	msg, err := scDiffUndo(g, in.Project, in.Path)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	jsonOut(w, map[string]any{"ok": true, "message": msg})
}

func (g *Gateway) handleDiffList(w http.ResponseWriter, r *http.Request) {
	proj := r.URL.Query().Get("project")
	if proj != "" && !scValidProject(proj) {
		writeErr(w, 400, "اسم المشروع غير سليم")
		return
	}
	recs := scDiffHistory(proj)
	jsonOut(w, map[string]any{"count": len(recs), "edits": recs})
}
