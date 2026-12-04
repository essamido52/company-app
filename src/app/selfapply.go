package app

// A36 part 2: apply exactly the diff the owner approved, and take it back if a check that
// was green turns red.
//
// The program never edits itself while running: this edits the SOURCE tree the report was
// made from, and the change takes effect when that source is built. A diff is stored when it
// is shown, the approval records the hash of that exact diff, and the apply step refuses any
// item whose stored diff no longer matches what was approved or whose file no longer holds
// the lines the diff expects. It never regenerates a fix. Backups are kept, never deleted.

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type auditPatch struct {
	ID   string   `json:"id"`
	Path string   `json:"path"`
	Line int      `json:"line"` // 1-based line where Old starts
	Old  []string `json:"old"`
	New  []string `json:"new"`
	Hash string   `json:"hash"`
	At   string   `json:"at"`
	Diff string   `json:"diff"`
}

type auditApplyItem struct {
	ID     string `json:"id"`
	Path   string `json:"path"`
	Result string `json:"result"` // applied | skipped | rolled_back
	Why    string `json:"why,omitempty"`
}

type auditApplyLog struct {
	At         string           `json:"at"`
	Target     string           `json:"target"`
	Items      []auditApplyItem `json:"items"`
	Before     []auditCheck     `json:"before"`
	After      []auditCheck     `json:"after"`
	RolledBack bool             `json:"rolled_back"`
	Why        string           `json:"why,omitempty"`
	Backup     string           `json:"backup,omitempty"`
}

type auditApplyStore struct {
	Patches  map[string]auditPatch `json:"patches"`
	Approved map[string]string     `json:"approved"` // finding id -> hash of the diff that was approved
	Log      []auditApplyLog       `json:"log"`
}

func (g *Gateway) applyPath() string { return filepath.Join(g.P.Data(), "selfaudit_apply.json") }

func (g *Gateway) applyLoad() auditApplyStore {
	var st auditApplyStore
	readJSON(g.applyPath(), &st)
	if st.Patches == nil {
		st.Patches = map[string]auditPatch{}
	}
	if st.Approved == nil {
		st.Approved = map[string]string{}
	}
	return st
}

func patchHash(p auditPatch) string {
	h := sha256.New()
	h.Write([]byte(p.Path + "\x00" + strconv.Itoa(p.Line) + "\x00" + strings.Join(p.Old, "\n") + "\x00" + strings.Join(p.New, "\n")))
	return hex.EncodeToString(h.Sum(nil))
}

func patchDiff(p auditPatch) string {
	var b strings.Builder
	b.WriteString("--- " + p.Path + "\n+++ " + p.Path + "\n@@ " + strconv.Itoa(p.Line) + " @@\n")
	for _, l := range p.Old {
		b.WriteString("-" + l + "\n")
	}
	for _, l := range p.New {
		b.WriteString("+" + l + "\n")
	}
	return b.String()
}

// safeRel resolves a report path inside dir, refusing anything that leaves it.
func safeRel(dir, rel string) (string, bool) {
	if rel == "" || filepath.IsAbs(rel) || strings.Contains(rel, "..") {
		return "", false
	}
	abs := filepath.Join(dir, filepath.FromSlash(rel))
	r, err := filepath.Rel(dir, abs)
	if err != nil || strings.HasPrefix(r, "..") {
		return "", false
	}
	return abs, true
}

func splitKeep(b []byte) ([]string, string) {
	s := string(b)
	nl := "\n"
	if strings.Contains(s, "\r\n") {
		nl = "\r\n"
	}
	return strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n"), nl
}

// patchMatches says whether the file holds exactly the old lines at the diff's line.
func patchMatches(abs string, p auditPatch) (string, bool) {
	b, err := os.ReadFile(abs)
	if err != nil {
		return "الملف مش موجود أو مش بيتقري", false
	}
	lines, _ := splitKeep(b)
	if p.Line < 1 || p.Line-1+len(p.Old) > len(lines) || len(p.Old) == 0 {
		return "السطور المتوقعة مش في الملف", false
	}
	for i, l := range p.Old {
		if lines[p.Line-1+i] != l {
			return "الملف اتغير: السطور مابقتش زي اللي اتعرض", false
		}
	}
	return "", true
}

func patchedBytes(b []byte, p auditPatch) []byte {
	lines, nl := splitKeep(b)
	out := append([]string{}, lines[:p.Line-1]...)
	out = append(out, p.New...)
	out = append(out, lines[p.Line-1+len(p.Old):]...)
	return []byte(strings.Join(out, nl))
}

func auditResolve(g *Gateway, target string) (string, bool) {
	if target == "self" {
		d, _ := g.selfSourceDir()
		return d, d != ""
	}
	if strings.HasPrefix(target, "project:") {
		_, d, _, ok := g.auditTarget(strings.TrimPrefix(target, "project:"))
		return d, ok
	}
	return "", false
}

func greenSet(cs []auditCheck) map[string]bool {
	m := map[string]bool{}
	for _, c := range cs {
		if c.OK {
			m[c.Name] = true
		}
	}
	return m
}

// auditApply applies the approved, unchanged diffs of the last report, checks before and
// after, and restores every file byte for byte if any check that was green is no longer.
func (g *Gateway) auditApply(rep auditReport) auditApplyLog {
	lg := auditApplyLog{At: time.Now().Format("2006-01-02 15:04:05"), Target: rep.Target}
	dir, ok := auditResolve(g, rep.Target)
	if !ok {
		lg.Why = "مش لاقي شجرة الكود اللي التقرير اتعمل عليها"
		return lg
	}
	st := g.applyLoad()
	type job struct {
		p   auditPatch
		abs string
	}
	var jobs []job
	inReport := map[string]bool{}
	for _, f := range rep.Findings {
		inReport[f.ID] = true
	}
	ids := []string{}
	for id, h := range st.Approved {
		if inReport[id] && h != "" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		p, has := st.Patches[id]
		it := auditApplyItem{ID: id, Path: p.Path}
		switch {
		case !has:
			it.Result, it.Why = "skipped", "مفيش diff متخزن للبند ده"
		case patchHash(p) != st.Approved[id]:
			it.Result, it.Why = "skipped", "الـdiff اتغير بعد الموافقة: لازم موافقة جديدة على اللي اتعرض"
		default:
			abs, safe := safeRel(dir, p.Path)
			if !safe {
				it.Result, it.Why = "skipped", "مسار مش سليم"
			} else if why, m := patchMatches(abs, p); !m {
				it.Result, it.Why = "skipped", why
			} else {
				jobs = append(jobs, job{p, abs})
			}
		}
		if it.Result != "" {
			lg.Items = append(lg.Items, it)
		}
	}
	// two diffs on overlapping lines of one file cannot both be exact: the later one waits
	sort.Slice(jobs, func(i, j int) bool {
		if jobs[i].abs != jobs[j].abs {
			return jobs[i].abs < jobs[j].abs
		}
		return jobs[i].p.Line > jobs[j].p.Line
	})
	var run []job
	for _, j := range jobs {
		clash := false
		for _, k := range run {
			if k.abs == j.abs && j.p.Line+len(j.p.Old) > k.p.Line {
				clash = true
			}
		}
		if clash {
			lg.Items = append(lg.Items, auditApplyItem{ID: j.p.ID, Path: j.p.Path, Result: "skipped", Why: "بيتداخل مع diff تاني في نفس الملف"})
			continue
		}
		run = append(run, j)
	}
	if len(run) == 0 {
		lg.Why = "مفيش diff معتمد وسليم يتطبق"
		g.applyAppend(lg)
		return lg
	}
	lg.Before = auditChecks(dir)
	for _, c := range lg.Before {
		if c.Note != "" {
			lg.Why = "مفيش فحص حقيقي أقارن بيه، فمطبقتش حاجة: " + c.Note
			g.applyAppend(lg)
			return lg
		}
	}
	// backup before the first write; never deleted
	bdir := filepath.Join(g.P.Data(), "selfaudit_backup", strings.NewReplacer(":", "", " ", "_").Replace(lg.At))
	orig := map[string][]byte{}
	for _, j := range run {
		if _, seen := orig[j.abs]; seen {
			continue
		}
		b, err := os.ReadFile(j.abs)
		if err != nil {
			lg.Why = "مقدرتش أقرا ملف قبل التطبيق: " + err.Error()
			g.applyAppend(lg)
			return lg
		}
		orig[j.abs] = b
		bp := filepath.Join(bdir, filepath.FromSlash(j.p.Path))
		os.MkdirAll(filepath.Dir(bp), 0o755)
		os.WriteFile(bp, b, 0o644)
	}
	lg.Backup = bdir
	restore := func() {
		for abs, b := range orig {
			os.WriteFile(abs, b, 0o644)
		}
	}
	for _, j := range run { // descending line per file, so earlier line numbers stay true
		cur, err := os.ReadFile(j.abs)
		if err == nil {
			err = os.WriteFile(j.abs, patchedBytes(cur, j.p), 0o644)
		}
		if err != nil {
			restore()
			lg.RolledBack, lg.Why = true, "فشلت كتابة ملف: "+err.Error()
			for _, k := range run {
				lg.Items = append(lg.Items, auditApplyItem{ID: k.p.ID, Path: k.p.Path, Result: "rolled_back", Why: lg.Why})
			}
			g.applyAppend(lg)
			return lg
		}
	}
	lg.After = auditChecks(dir)
	was, now := greenSet(lg.Before), greenSet(lg.After)
	var broke []string
	for name := range was {
		if !now[name] {
			broke = append(broke, name)
		}
	}
	sort.Strings(broke)
	if len(broke) > 0 || len(lg.After) < len(lg.Before) {
		restore()
		lg.RolledBack = true
		lg.Why = "فحص كان أخضر وبقى أحمر: " + strings.Join(broke, "، ") + ". رجّعت الملفات زي ما كانت"
		for _, j := range run {
			lg.Items = append(lg.Items, auditApplyItem{ID: j.p.ID, Path: j.p.Path, Result: "rolled_back", Why: lg.Why})
		}
	} else {
		for _, j := range run {
			lg.Items = append(lg.Items, auditApplyItem{ID: j.p.ID, Path: j.p.Path, Result: "applied"})
		}
		lg.Why = "اتطبق على الكود المصدري. هيشتغل لما تبني النسخة الجديدة: البرنامج الشغال ماتغيرش"
	}
	g.applyAppend(lg)
	g.logDecision("selfaudit", "تطبيق دفعة: "+lg.Why, "")
	return lg
}

func (g *Gateway) applyAppend(lg auditApplyLog) {
	st := g.applyLoad()
	st.Log = append(st.Log, lg)
	if len(st.Log) > 50 {
		st.Log = st.Log[len(st.Log)-50:]
	}
	writeJSON(g.applyPath(), st)
}

func (g *Gateway) registerSelfApply(mux *http.ServeMux) {
	// store the exact diff for one finding; it is shown back so the owner approves THAT text
	mux.HandleFunc("/api/selfaudit/patch", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID   string   `json:"id"`
			Line int      `json:"line"`
			Old  []string `json:"old"`
			New  []string `json:"new"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		if !selfIDRe.MatchString(in.ID) {
			writeErr(w, 400, "رقم اقتراح مش سليم")
			return
		}
		rep := g.auditLoad()
		var f *auditFinding
		for i := range rep.Findings {
			if rep.Findings[i].ID == in.ID {
				f = &rep.Findings[i]
			}
		}
		if f == nil {
			writeErr(w, 404, "البند مش في آخر تقرير")
			return
		}
		dir, ok := auditResolve(g, rep.Target)
		if !ok {
			writeErr(w, 404, "مش لاقي شجرة الكود")
			return
		}
		abs, safe := safeRel(dir, f.Path)
		p := auditPatch{ID: in.ID, Path: f.Path, Line: in.Line, Old: in.Old, New: in.New, At: g.now().Format("2006-01-02 15:04:05")}
		if !safe {
			writeErr(w, 400, "مسار مش سليم")
			return
		}
		if why, m := patchMatches(abs, p); !m {
			writeErr(w, 409, why)
			return
		}
		p.Hash, p.Diff = patchHash(p), patchDiff(p)
		st := g.applyLoad()
		st.Patches[in.ID] = p
		delete(st.Approved, in.ID) // a new diff needs a new approval
		writeJSON(g.applyPath(), st)
		jsonOut(w, map[string]any{"ok": true, "diff": p.Diff, "hash": p.Hash, "note": "ده الـdiff بالحرف. الموافقة بتتسجل على الـhash ده بالظبط"})
	})
	mux.HandleFunc("/api/selfaudit/patches", func(w http.ResponseWriter, r *http.Request) {
		st := g.applyLoad()
		jsonOut(w, map[string]any{"patches": st.Patches, "approved": st.Approved})
	})
	mux.HandleFunc("/api/selfaudit/apply", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, 405, "POST only")
			return
		}
		rep := g.auditLoad()
		if rep.At == "" {
			writeErr(w, 404, "مفيش تقرير. اعمل تقرير أثر الأول")
			return
		}
		jsonOut(w, g.auditApply(rep))
	})
	mux.HandleFunc("/api/selfaudit/applied", func(w http.ResponseWriter, r *http.Request) {
		st := g.applyLoad()
		jsonOut(w, map[string]any{"log": st.Log})
	})
}
