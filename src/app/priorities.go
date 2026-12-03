package app

// Stream 5 / item 25: project priorities.
//
// Mo runs more than one project, so each project gets a priority 1..3
// (1 = highest). The parallel scheduler reads this order when it has to choose
// what to run next, and the list endpoint shows the priority next to the real
// ledger progress so the order is never a mystery. Stored in one small JSON
// file under data/; no shared file is touched.

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	prioTop      = 1 // highest
	prioLow      = 3 // lowest
	prioUnset    = 0 // no priority recorded for this project
	prioUnsetKey = 4 // sorting key for "no priority": after every set project
)

type prioEntry struct {
	Project  string `json:"project"`
	Priority int    `json:"priority"`
	Note     string `json:"note,omitempty"`
	Set      string `json:"set"`
}

type prioFile struct {
	Version int                  `json:"version"`
	Items   map[string]prioEntry `json:"items"`
}

func (g *Gateway) prioPath() string { return filepath.Join(g.P.Data(), "priorities.json") }

func (g *Gateway) loadPrio() prioFile {
	pf := prioFile{Version: 1, Items: map[string]prioEntry{}}
	if err := readJSON(g.prioPath(), &pf); err != nil {
		return prioFile{Version: 1, Items: map[string]prioEntry{}}
	}
	if pf.Items == nil {
		pf.Items = map[string]prioEntry{}
	}
	return pf
}

func (g *Gateway) savePrio(pf prioFile) error {
	pf.Version = 1
	if pf.Items == nil {
		pf.Items = map[string]prioEntry{}
	}
	return writeJSON(g.prioPath(), pf)
}

// priorityOf returns the stored priority, or prioUnset when the project has none.
func (g *Gateway) priorityOf(project string) int {
	e, ok := g.loadPrio().Items[project]
	if !ok || e.Priority < prioTop || e.Priority > prioLow {
		return prioUnset
	}
	return e.Priority
}

func (g *Gateway) prioSet(project string, n int, note string) error {
	pf := g.loadPrio()
	pf.Items[project] = prioEntry{Project: project, Priority: n, Note: strings.TrimSpace(note), Set: g.now().Format("2006-01-02 15:04:05")}
	return g.savePrio(pf)
}

func (g *Gateway) prioClear(project string) error {
	pf := g.loadPrio()
	delete(pf.Items, project)
	return g.savePrio(pf)
}

// prioProjectDirs lists the real project folders, same filter the projects page uses.
func (g *Gateway) prioProjectDirs() []string {
	ents, err := os.ReadDir(filepath.Join(g.P.Root, "projects"))
	if err != nil {
		return nil
	}
	var out []string
	for _, d := range ents {
		if !d.IsDir() || !projectNameRe.MatchString(d.Name()) {
			continue
		}
		if strings.HasPrefix(d.Name(), "selftest-") {
			continue // internal self-test runs never appear to the owner
		}
		out = append(out, d.Name())
	}
	sort.Strings(out)
	return out
}

// projectStartable says whether the engine can really start this project now,
// and why not when it cannot. It repeats the engine's own start conditions on
// purpose, so the scheduler can report the reason before trying.
func (g *Gateway) projectStartable(project string) (bool, string) {
	if g.Mem == nil {
		return false, "الذاكرة مش شغالة"
	}
	dir := filepath.Join(g.P.Root, "projects", project)
	spec, err := os.ReadFile(filepath.Join(dir, "SPEC.md"))
	if err != nil {
		return false, "مفيش مواصفات للمشروع ده لسه"
	}
	if !specApproved(dir, spec) {
		return false, "المواصفات لسه مش متوافق عليها"
	}
	next, err := g.Mem.NextItems(project, 1)
	if err != nil {
		return false, "قراءة الخطة فشلت: " + err.Error()
	}
	if len(next) == 0 {
		return false, "مفيش نقاط فاضلة في الخطة"
	}
	return true, ""
}

// prioSortKey turns a stored priority into a sort key (unset goes last).
func prioSortKey(n int) int {
	if n < prioTop || n > prioLow {
		return prioUnsetKey
	}
	return n
}

// prioPending returns the number of items still not accepted.
func (g *Gateway) prioPending(project string) int {
	if g.Mem == nil {
		return 0
	}
	accepted, total, err := g.Mem.Progress(project)
	if err != nil {
		return 0
	}
	if total-accepted < 0 {
		return 0
	}
	return total - accepted
}

// readyProjectsByPriority is the run order: highest priority first, then the
// project closest to finishing (so something lands), then the name.
func (g *Gateway) readyProjectsByPriority() []string {
	type cand struct {
		name    string
		prio    int
		pending int
	}
	var cs []cand
	for _, p := range g.prioProjectDirs() {
		if ok, _ := g.projectStartable(p); !ok {
			continue
		}
		cs = append(cs, cand{p, prioSortKey(g.priorityOf(p)), g.prioPending(p)})
	}
	sort.SliceStable(cs, func(i, j int) bool {
		if cs[i].prio != cs[j].prio {
			return cs[i].prio < cs[j].prio
		}
		if cs[i].pending != cs[j].pending {
			return cs[i].pending < cs[j].pending
		}
		return cs[i].name < cs[j].name
	})
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.name)
	}
	return out
}

type prioRow struct {
	Project  string `json:"project"`
	Priority int    `json:"priority"`
	Note     string `json:"note,omitempty"`
	Set      string `json:"set,omitempty"`
	Status   string `json:"status"`
	Accepted int    `json:"accepted"`
	Total    int    `json:"total"`
	Pending  int    `json:"pending"`
	Ready    bool   `json:"ready"`
	Reason   string `json:"reason,omitempty"`
}

func (g *Gateway) prioRowOf(p string) prioRow {
	row := prioRow{Project: p, Priority: prioUnset, Status: g.engine().State(p).Status}
	if e, ok := g.loadPrio().Items[p]; ok {
		row.Priority = e.Priority
		row.Note = e.Note
		row.Set = e.Set
	}
	if g.Mem != nil {
		if a, t, err := g.Mem.Progress(p); err == nil {
			row.Accepted, row.Total = a, t
			if t-a > 0 {
				row.Pending = t - a
			}
		}
	}
	row.Ready, row.Reason = g.projectStartable(p)
	return row
}

// prioRows returns every project, in the order the scheduler would pick them.
func (g *Gateway) prioRows() []prioRow {
	rows := []prioRow{}
	for _, p := range g.prioProjectDirs() {
		rows = append(rows, g.prioRowOf(p))
	}
	sort.SliceStable(rows, func(i, j int) bool {
		ki, kj := prioSortKey(rows[i].Priority), prioSortKey(rows[j].Priority)
		if ki != kj {
			return ki < kj
		}
		if rows[i].Pending != rows[j].Pending {
			return rows[i].Pending < rows[j].Pending
		}
		return rows[i].Project < rows[j].Project
	})
	return rows
}

// POST /api/priority/set {project, priority, note}
func (g *Gateway) handlePrioritySet(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Project  string `json:"project"`
		Priority int    `json:"priority"`
		Note     string `json:"note"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	if !projectNameRe.MatchString(in.Project) {
		writeErr(w, 400, "اسم المشروع غير سليم (حروف إنجليزي وأرقام وشرطة بس)")
		return
	}
	if in.Priority < prioTop || in.Priority > prioLow {
		writeErr(w, 400, "الأولوية من 1 لـ 3 (1 = الأعلى)")
		return
	}
	if fi, err := os.Stat(filepath.Join(g.P.Root, "projects", in.Project)); err != nil || !fi.IsDir() {
		writeErr(w, 400, "المشروع ده مش موجود")
		return
	}
	if err := g.prioSet(in.Project, in.Priority, in.Note); err != nil {
		writeErr(w, 500, "حفظ الأولوية فشل: "+err.Error())
		return
	}
	g.logDecision("priority", "أولوية "+in.Project+" = "+strconv.Itoa(in.Priority), strings.TrimSpace(in.Note))
	jsonOut(w, map[string]any{"ok": "اتحفظت", "row": g.prioRowOf(in.Project)})
}

// POST /api/priority/clear {project} or {all:true}
func (g *Gateway) handlePriorityClear(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Project string `json:"project"`
		All     bool   `json:"all"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	if in.All {
		if err := g.savePrio(prioFile{Version: 1, Items: map[string]prioEntry{}}); err != nil {
			writeErr(w, 500, "مسح الأولويات فشل: "+err.Error())
			return
		}
		g.logDecision("priority", "مسح كل الأولويات", "طلب من الواجهة")
		jsonOut(w, map[string]any{"ok": "اتمسحت", "count": 0})
		return
	}
	if !projectNameRe.MatchString(in.Project) {
		writeErr(w, 400, "اسم المشروع غير سليم")
		return
	}
	if err := g.prioClear(in.Project); err != nil {
		writeErr(w, 500, "مسح الأولوية فشل: "+err.Error())
		return
	}
	jsonOut(w, map[string]any{"ok": "اتمسحت", "project": in.Project})
}

// GET /api/priority/list
func (g *Gateway) handlePriorityList(w http.ResponseWriter, r *http.Request) {
	rows := g.prioRows()
	set := 0
	for _, row := range rows {
		if row.Priority != prioUnset {
			set++
		}
	}
	jsonOut(w, map[string]any{
		"items": rows,
		"count": len(rows),
		"set":   set,
		"order": g.readyProjectsByPriority(),
	})
}
