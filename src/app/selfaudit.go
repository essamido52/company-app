package app

// A36 part 1: an impact report before any change.
//
// The pass reads the code, runs the real checks the program can run on that code, and
// writes down what a change would touch and which checks prove the old behaviour still
// works. It never edits a file: applying a batch is a separate step that runs only after
// the owner approves it, and that step is not part of this file.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type auditCheck struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Ms   int64  `json:"ms"`
	Out  string `json:"out,omitempty"`
	Note string `json:"note,omitempty"`
}

type auditImpact struct {
	Files  []string `json:"files"`
	Area   string   `json:"area"`
	Checks []string `json:"checks"`
	Risk   string   `json:"risk"`
}

type auditFinding struct {
	ID       string      `json:"id"`
	Rule     string      `json:"rule"`
	Severity string      `json:"severity"`
	Title    string      `json:"title"`
	Path     string      `json:"path"`
	Line     int         `json:"line"`
	Proposal string      `json:"proposal"`
	Impact   auditImpact `json:"impact"`
}

type auditReport struct {
	At        string            `json:"at"`
	Target    string            `json:"target"`
	Source    string            `json:"source"`
	How       string            `json:"how"`
	Checks    []auditCheck      `json:"checks"`
	Findings  []auditFinding    `json:"findings"`
	Counts    map[string]int    `json:"counts"`
	Decisions map[string]string `json:"decisions,omitempty"`
	Note      string            `json:"note"`
}

func (g *Gateway) auditPath() string { return filepath.Join(g.P.Data(), "selfaudit.json") }

// auditArea says what a rule touches and which checks would prove a fix did not break it.
// It is a map from the rule to the area, never a guess about the specific file.
func auditArea(rule string) (string, []string) {
	switch rule {
	case "hardcoded_secret":
		return "أسرار في الكود: أي مسار بيقرا إعدادات أو بيتكلم مع مزود", []string{"go build ./...", "go vet ./...", "go test ./app -run Secrets"}
	case "empty_error_block":
		return "معالجة الأخطاء: المسار اللي بيعتمد على الخطأ ده", []string{"go build ./...", "go vet ./...", "go test ./app"}
	case "panic_in_code":
		return "مسار ممكن يوقف البرنامج: أي كود بيستدعي الدالة دي", []string{"go build ./...", "go vet ./...", "go test ./app"}
	case "long_function":
		return "دالة كبيرة: صعب تتغطى باختبار واحد، والفصل ممكن يغيّر التوقيع", []string{"go build ./...", "go test ./app"}
	case "missing_test":
		return "ملف من غير اختبار: أي تعديل فيه مش محمي", []string{"go test ./app", "go build ./..."}
	case "duplicate_block":
		return "كود مكرر: أي تعديل لازم يتعمل في المكانين", []string{"go build ./...", "go test ./app"}
	case "route_no_method":
		return "مسار API من غير فحص طريقة: أي عميل يقدر ينادي بأي method", []string{"go test ./app", "go build ./..."}
	}
	return "عام: الملف اللي فيه الملاحظة", []string{"go build ./...", "go vet ./...", "go test ./app"}
}

// auditChecks runs the checks that are real for this tree. No toolchain or no module means
// the check is not available, and that is said plainly instead of faking a result.
func auditChecks(dir string) []auditCheck {
	if _, err := exec.LookPath("go"); err != nil {
		return []auditCheck{{Name: "go", Note: "مفيش Go على الجهاز، فالفحص الحقيقي مش متاح"}}
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		return []auditCheck{{Name: "go.mod", Note: "مفيش go.mod في المجلد ده، فمفيش فحص حقيقي يتشغّل"}}
	}
	var out []auditCheck
	for _, c := range []struct {
		name string
		args []string
	}{
		{"go build ./...", []string{"build", "./..."}},
		{"go vet ./...", []string{"vet", "./..."}},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		cmd := hiddenCommandContext(ctx, "go", c.args...)
		cmd.Dir = dir
		start := time.Now()
		b, err := cmd.CombinedOutput()
		ms := time.Since(start).Milliseconds()
		cancel()
		ch := auditCheck{Name: c.name, OK: err == nil, Ms: ms}
		if err != nil {
			ch.Out = trunc(strings.TrimSpace(string(b)), 2000)
		}
		out = append(out, ch)
	}
	return out
}

// auditRun builds the report for one target. It only reads.
func (g *Gateway) auditRun(target, dir, how string) auditReport {
	rep := auditReport{
		At:     time.Now().Format("2006-01-02 15:04:05"),
		Target: target, Source: dir, How: how,
		Counts: map[string]int{"high": 0, "medium": 0, "low": 0},
		Note:   "ده تقرير أثر قبل أي تغيير: البرنامج مابيعدلش كود لوحده. الفحوصات اللي فوق اتشغلت على الكود الحالي (حالة «قبل»)، والقرار على مستوى الدفعة لمستخدم البرنامج",
	}
	props, files, err := g.selfReviewDir(target, dir)
	if err != nil {
		rep.Note = "مقدرتش أقرا الكود: " + err.Error()
		return rep
	}
	rep.Checks = auditChecks(dir)
	rep.Counts["files"] = files
	st := g.loadSelfReview()
	rep.Decisions = map[string]string{}
	for _, p := range props {
		area, checks := auditArea(p.Rule)
		rep.Findings = append(rep.Findings, auditFinding{
			ID: p.ID, Rule: p.Rule, Severity: p.Severity, Title: p.Title,
			Path: p.Path, Line: p.Line, Proposal: p.Proposal,
			Impact: auditImpact{Files: []string{p.Path}, Area: area, Checks: checks, Risk: p.Severity},
		})
		rep.Counts[p.Severity]++
		if d, ok := st.Decisions[p.ID]; ok {
			rep.Decisions[p.ID] = d.Status
		}
	}
	sort.Slice(rep.Findings, func(i, j int) bool {
		if rep.Findings[i].Path != rep.Findings[j].Path {
			return rep.Findings[i].Path < rep.Findings[j].Path
		}
		return rep.Findings[i].Line < rep.Findings[j].Line
	})
	return rep
}

func (g *Gateway) auditSave(rep auditReport) { writeJSON(g.auditPath(), rep) }

func (g *Gateway) auditLoad() auditReport {
	var rep auditReport
	readJSON(g.auditPath(), &rep)
	return rep
}

// auditTarget picks the tree: a named project, or the program's own source.
func (g *Gateway) auditTarget(project string) (target, dir, how string, ok bool) {
	if project != "" {
		d := g.projectDir(project)
		if st, err := os.Stat(d); err != nil || !st.IsDir() {
			return "", "", "", false
		}
		return "project:" + project, d, "مجلد المشروع", true
	}
	d, how := g.selfSourceDir()
	if d == "" {
		return "self", "", "", false
	}
	return "self", d, how, true
}

func (g *Gateway) registerSelfAudit(mux *http.ServeMux) {
	mux.HandleFunc("/api/selfaudit", func(w http.ResponseWriter, r *http.Request) {
		rep := g.auditLoad()
		if rep.At == "" {
			jsonOut(w, map[string]any{"report": rep, "note": "لسه ماحصلش فحص. اضغط «اعمل تقرير أثر» عشان أشوف الكود والفحوصات الحالية"})
			return
		}
		jsonOut(w, map[string]any{"report": rep})
	})
	mux.HandleFunc("/api/selfaudit/run", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, 405, "POST only")
			return
		}
		project := r.URL.Query().Get("project")
		if project != "" && !g.okProject(w, project) {
			return
		}
		target, dir, how, ok := g.auditTarget(project)
		if !ok {
			writeErr(w, 404, "مفيش كود مصدري أقدر أقراه: مش موجود في النسخة دي، ومفيش مشروع محدد. حدد مشروع بالاسم أو حط مسار الكود في COMPANYAPP_SRC")
			return
		}
		rep := g.auditRun(target, dir, how)
		g.auditSave(rep)
		jsonOut(w, rep)
	})
	// batch decision: the owner decides the whole list at once, and can drop items from it
	mux.HandleFunc("/api/selfaudit/decide", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, 405, "POST only")
			return
		}
		var in struct {
			Action string   `json:"action"`
			IDs    []string `json:"ids"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		action := strings.ToLower(strings.TrimSpace(in.Action))
		if action != "approve" && action != "reject" {
			writeErr(w, 400, "الإجراء لازم يكون approve أو reject")
			return
		}
		if len(in.IDs) == 0 {
			writeErr(w, 400, "مفيش بنود محددة")
			return
		}
		st := g.loadSelfReview()
		now := g.now().Format("2006-01-02 15:04:05")
		status := map[string]string{"approve": "approved", "reject": "rejected"}[action]
		n := 0
		for _, id := range in.IDs {
			if !selfIDRe.MatchString(id) {
				writeErr(w, 400, "رقم اقتراح مش سليم: "+id)
				return
			}
			st.Decisions[id] = selfDecision{Status: status, At: now, Note: "قرار دفعة"}
			n++
		}
		st.LastRun, st.Target = now, "batch:"+action
		if err := writeJSON(g.selfReviewPath(), st); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		g.logDecision("selfaudit", "قرار دفعة "+action+" ("+strconv.Itoa(n)+" بند)", "")
		rep := g.auditLoad()
		if rep.Decisions == nil {
			rep.Decisions = map[string]string{}
		}
		ast := g.applyLoad()
		for _, id := range in.IDs {
			rep.Decisions[id] = status
			if action == "approve" {
				if p, has := ast.Patches[id]; has {
					ast.Approved[id] = patchHash(p) // the approval is for this exact diff
				}
			} else {
				delete(ast.Approved, id)
			}
		}
		writeJSON(g.applyPath(), ast)
		g.auditSave(rep)
		jsonOut(w, map[string]any{"ok": true, "decided": n, "status": status, "note": "اتسجل القرار بس. التطبيق خطوة منفصلة بزرار: بتنفّذ نفس الـdiff اللي اتوافق عليه بالـhash، وأي فحص كان أخضر وبقى أحمر بيرجّع التغيير"})
	})
}

// auditHashOf hashes the files of a tree, so a test can prove the pass changed nothing.
func auditHashOf(dir string) string {
	h := sha256.New()
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() {
			return nil
		}
		if strings.HasSuffix(p, ".go") {
			if b, err := os.ReadFile(p); err == nil {
				io.WriteString(h, p)
				h.Write(b)
			}
		}
		return nil
	})
	return hex.EncodeToString(h.Sum(nil))
}
