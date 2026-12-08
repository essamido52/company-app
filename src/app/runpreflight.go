// Before a run starts, say exactly what is missing and which page fixes it. A first run
// used to stop on one bare line ("مفيش مواصفات للمشروع ده لسه") and leave the owner to guess
// the rest of the chain: key, spec, approval, plan. The preflight lists the whole chain in
// the order it has to be done, so nothing stalls on a step nobody mentioned.

package app

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// preflightStep is one link in the chain from "new project" to a running project.
type preflightStep struct {
	Key  string `json:"key"`  // stable id: key, spec, approve, plan, folder
	OK   bool   `json:"ok"`   // true when this step is done
	What string `json:"what"` // what the step is
	Why  string `json:"why"`  // what is wrong right now ("" when ok)
	Fix  string `json:"fix"`  // the one action that fixes it
	Page string `json:"page"` // the page where that action lives
}

// runPreflight walks the chain for one project. ready is true only when every step is done.
func (g *Gateway) runPreflight(project string) (steps []preflightStep, ready bool) {
	dir := filepath.Join(g.P.Root, "projects", project)

	// 1) a provider key: without one the program cannot talk to any model
	keyOK := len(g.candidates("auto")) > 0
	steps = append(steps, preflightStep{
		Key: "key", OK: keyOK, What: "مفتاح مزود واحد على الأقل",
		Why:  "مفيش مفتاح مزود مضبوط، فالبرنامج مش هيعرف يكلم أي موديل",
		Fix:  "افتح الحسابات والمزودين وضيف مفتاح واحد (فيه مجاني)",
		Page: "prov",
	})

	// 2) the spec file
	spec, specErr := os.ReadFile(filepath.Join(dir, "SPEC.md"))
	steps = append(steps, preflightStep{
		Key: "spec", OK: specErr == nil, What: "ملف المواصفات (SPEC.md)",
		Why:  "مفيش مواصفات للمشروع ده لسه",
		Fix:  "افتح الخطة واكتب المواصفات أو ولّدها",
		Page: "plan",
	})

	// 3) the owner approved that spec
	approved := specErr == nil && specApproved(dir, spec)
	steps = append(steps, preflightStep{
		Key: "approve", OK: approved, What: "موافقتك على المواصفات",
		Why:  "المواصفات لازم تتوافق عليها الأول (قبل أي تنفيذ)",
		Fix:  "من صفحة الخطة دوس موافقة على المواصفات",
		Page: "plan",
	})

	// 4) a plan with something left to do
	hasItems := false
	if g.Mem != nil {
		if nx, err := g.Mem.NextItems(project, 1); err == nil && len(nx) > 0 {
			hasItems = true
		}
	}
	steps = append(steps, preflightStep{
		Key: "plan", OK: hasItems, What: "خطة فيها نقاط لسه فاضلة",
		Why:  planEmptyReason(g.Mem, project),
		Fix:  "من صفحة الخطة ضيف النقاط (استيراد خطة أو كتابة يدوية)",
		Page: "plan",
	})

	// 5) the verification tool the gates need is installed. Without it the build and the
	// tests never run, and a run that accepts code it never built is the worst failure
	// this program can make. The program installs Go itself; this step shows the truth.
	srcs := dirSourceFiles(dir)
	miss := MissingTools(dir, srcs)
	toolWhy := ""
	switch {
	case len(miss) > 0:
		toolWhy = "أداة التحقق مش منصبة: " + strings.Join(miss, "، ") + "، فمفيش كود هيتحسب متحقق منه"
	}
	steps = append(steps, preflightStep{
		Key: "tool", OK: len(miss) == 0, What: "أداة التحقق منصبة (Go)",
		Why:  toolWhy,
		Fix:  "البرنامج بينزّل نسخة Go الرسمية لوحده في مجلده أول تشغيل؛ لو التنزيل فشل نزّلها من go.dev وبعدين شغّل تاني",
		Page: "dash",
	})

	// 6) the project folder can actually be written (an antivirus or a read-only folder
	// stops the first run halfway, and the reason looked like a model failure)
	folderOK := false
	if err := os.MkdirAll(dir, 0o755); err == nil {
		if f, ferr := os.CreateTemp(dir, ".zx-write-*"); ferr == nil {
			f.Close()
			os.Remove(f.Name())
			folderOK = true
		}
	}
	steps = append(steps, preflightStep{
		Key: "folder", OK: folderOK, What: "مجلد المشروع بيتكتب فيه",
		Why:  "مجلد المشروع مش مقدر أكتب فيه",
		Fix:  "اتأكد إن المجلد مش مقفول بصلاحيات، ولو ويندوز اسأل الانتي فيروس",
		Page: "dash",
	})

	ready = true
	for _, s := range steps {
		if !s.OK {
			ready = false
		}
	}
	return steps, ready
}

// preflightSummary is the message the start button returns: the first problem in the same
// words as before, then the whole remaining list in order, so one click shows everything.
func preflightSummary(steps []preflightStep) string {
	var first string
	var rest []string
	for _, s := range steps {
		if s.OK {
			continue
		}
		if first == "" {
			first = s.Why
		}
		rest = append(rest, fmt.Sprintf("%d) %s: %s (صفحة %s)", len(rest)+1, s.What, s.Fix, pageLabel(s.Page)))
	}
	if first == "" {
		return ""
	}
	if len(rest) <= 1 {
		return first
	}
	return first + "\nاللي ناقص بالترتيب:\n" + strings.Join(rest, "\n")
}

// pageLabel is the page's Arabic name, for a message the owner reads.
func pageLabel(key string) string {
	for _, p := range runbookPages() {
		if p.Key == key {
			return p.Title
		}
	}
	return key
}

// handleRunPreflight serves the chain for the run page: GET /api/run/preflight?project=x.
func (g *Gateway) handleRunPreflight(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("project")
	if !g.okProject(w, p) {
		return
	}
	steps, ready := g.runPreflight(p)
	jsonOut(w, map[string]any{"ok": true, "project": p, "ready": ready, "steps": steps, "summary": preflightSummary(steps)})
}
