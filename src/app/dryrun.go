package app

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DryRunFile is what one file of a previewed item would look like on disk.
type DryRunFile struct {
	Path    string `json:"path"`
	Action  string `json:"action"` // جديد / متغيّر / زي ما هو / مرفوض
	Bytes   int    `json:"bytes"`
	Added   int    `json:"added,omitempty"`
	Removed int    `json:"removed,omitempty"`
	Why     string `json:"why,omitempty"`
}

// DryRunResult is a preview of one plan item: the files the builder would write and
// what would happen to each, computed without touching the project.
type DryRunResult struct {
	Project  string       `json:"project"`
	Item     int          `json:"item"`
	ItemText string       `json:"item_text"`
	Files    []DryRunFile `json:"files"`
	Writable int          `json:"writable"`
	Rejected int          `json:"rejected"`
	Model    string       `json:"model,omitempty"`
	Note     string       `json:"note"`
	Error    string       `json:"error,omitempty"`
}

// dryRunTimeout bounds one preview: one model call plus local work.
const dryRunTimeout = 6 * time.Minute

// DryRun asks the builder for the next plan item and reports exactly what it would
// write, then stops. It writes nothing, runs no gates, accepts no item and changes
// no memory: the real run stays the only thing that touches the project.
func (e *Engine) DryRun(ctx context.Context, project string) DryRunResult {
	res := DryRunResult{
		Project: project,
		Note:    "معاينة بس: مفيش أي كتابة على المشروع، مفيش قبول للنقطة، والفحوصات مش بتتطبق في المعاينة (بتتطبق في التشغيل الحقيقي). المعاينة بتستهلك استدعاء موديل واحد زي التشغيل بالظبط.",
	}
	if e.g == nil || e.g.Mem == nil {
		res.Error = "الذاكرة مش شغالة"
		return res
	}
	dir := e.projDir(project)
	spec, err := os.ReadFile(filepath.Join(dir, "SPEC.md"))
	if err != nil {
		res.Error = "مفيش مواصفات للمشروع ده لسه"
		return res
	}
	if !specApproved(dir, spec) {
		res.Note += " المواصفات لسه مش متوافق عليها، والمعاينة مابتحفظش حاجة فمفيش خطر."
	}
	items, err := e.g.Mem.NextItems(project, 1)
	if err != nil {
		res.Error = "خطأ في الذاكرة: " + err.Error()
		return res
	}
	if len(items) == 0 {
		res.Error = "مفيش نقاط في الخطة، أو كلها اتقبلت"
		return res
	}
	it := items[0]
	res.Item, res.ItemText = it.Num, it.Text

	role, hint := "فريق البناء", "auto-build"
	if arch, edit, _ := e.g.archPick(); arch != nil && edit != nil && arch.Model != edit.Model {
		role, hint = "المعماري", "auto-strong"
	}
	// an unregistered Run: the preview shows progress like a run but never appears
	// in the dashboard and never blocks a real run
	r := &Run{st: RunState{Project: project, Status: "running"}}
	prompt := toolsLine() + "\nالمواصفات:\n" + string(spec) + "\n\n" + e.readProjectContext(dir, 60000) +
		"\nالنقطة " + fmt.Sprint(it.Num) + " (" + it.Phase + " / " + it.Step + "):\n" + it.Text
	out, err := e.call(ctx, r, project, role, hint, it.Num, []Msg{{"system", builderSystem}, {"user", prompt}})
	if err != nil {
		if ctx.Err() != nil {
			res.Error = "المعاينة اتوقفت: " + ctx.Err().Error()
			return res
		}
		res.Error = "فشل استدعاء الموديل: " + err.Error()
		return res
	}
	r.mu.Lock()
	res.Model = r.st.Model
	r.mu.Unlock()
	if why := badOutput(out); why != "" {
		res.Error = "رد مرفوض: " + why
		return res
	}
	files := parseFiles(out)
	if len(files) == 0 {
		res.Error = "رد الموديل مفيهوش ولا ملف بالشكل المطلوب (=== FILE: path === ... === END ===)"
		return res
	}
	for _, f := range files {
		df := DryRunFile{Path: f.Path, Bytes: len(f.Content)}
		full, jerr := safeJoin(dir, f.Path)
		switch {
		case jerr != nil:
			df.Action, df.Why = "مرفوض", "مسار مرفوض"
		case strings.HasPrefix(filepath.ToSlash(f.Path), ".git/") || f.Path == "SPEC.md":
			df.Action, df.Why = "مرفوض", "المسار ده ممنوع على البناء"
		default:
			if ok, why := e.g.writeGate(role, f.Path, len(files)); !ok {
				df.Action, df.Why = "مرفوض", why
				break
			}
			old, rerr := os.ReadFile(full)
			if rerr != nil {
				df.Action = "جديد"
				df.Added = countLines(f.Content)
			} else if string(old) == f.Content {
				df.Action = "زي ما هو"
			} else {
				df.Action = "متغيّر"
				df.Added, df.Removed = lineDiff(string(old), f.Content)
			}
		}
		if df.Action == "مرفوض" {
			res.Rejected++
		} else {
			res.Writable++
		}
		res.Files = append(res.Files, df)
	}
	return res
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

// lineDiff counts added and removed lines between two texts with a plain LCS. Very
// large files are compared by their line counts instead: a preview does not need an
// exact diff of a 20k-line file, and the LCS table would cost too much memory.
func lineDiff(oldText, newText string) (added, removed int) {
	a := strings.Split(oldText, "\n")
	b := strings.Split(newText, "\n")
	if len(a)*len(b) > 4_000_000 {
		d := len(b) - len(a)
		if d > 0 {
			return d, 0
		}
		return 0, -d
	}
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for i := 1; i <= len(a); i++ {
		for j := 1; j <= len(b); j++ {
			if a[i-1] == b[j-1] {
				cur[j] = prev[j-1] + 1
			} else if prev[j] >= cur[j-1] {
				cur[j] = prev[j]
			} else {
				cur[j] = cur[j-1]
			}
		}
		prev, cur = cur, prev
	}
	lcs := prev[len(b)]
	return len(b) - lcs, len(a) - lcs
}

// handleRunDry previews one plan item for the settings page's "معاينة قبل الكتابة"
// button. It is a POST with {Project} and answers with DryRunResult.
func (g *Gateway) handleRunDry(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	var in struct{ Project string }
	if !readJSONBody(w, r, &in) || !g.okProject(w, in.Project) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), dryRunTimeout)
	defer cancel()
	jsonOut(w, g.engine().DryRun(ctx, in.Project))
}
