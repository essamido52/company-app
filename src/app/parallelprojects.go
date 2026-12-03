package app

// Stream 5 / item 24: parallel projects.
//
// The engine can already run one project at a time; this schedules several at
// once under a cap Mo sets (1..4). It starts real runs through Engine.Start,
// queues the rest, and starts the next one when a slot frees. Which project
// goes first comes from priorities.go (highest priority first). Nothing is
// faked: a project that cannot start is reported with the engine's own reason.

import (
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"
)

const (
	parallelMin     = 1
	parallelMax     = 4
	parallelDefault = 2
)

type parallelLimitFile struct {
	Version int `json:"version"`
	Limit   int `json:"limit"`
}

func (g *Gateway) parallelLimitPath() string { return filepath.Join(g.P.Data(), "parallel.json") }

func (g *Gateway) loadParallelLimit() int {
	var f parallelLimitFile
	if err := readJSON(g.parallelLimitPath(), &f); err != nil {
		return parallelDefault
	}
	if f.Limit < parallelMin || f.Limit > parallelMax {
		return parallelDefault
	}
	return f.Limit
}

func (g *Gateway) saveParallelLimit(n int) error {
	return writeJSON(g.parallelLimitPath(), parallelLimitFile{Version: 1, Limit: n})
}

// parallelSched is the per-gateway scheduler state: the cap, the waiting
// queue, the projects it manages, and the last reason for each decision.
type parallelSched struct {
	mu      sync.Mutex
	limit   int
	queue   []string
	managed map[string]bool
	reasons map[string]string
	notes   []string
	tick    time.Duration
	running bool
	stopCh  chan struct{}
}

var parallelReg = struct {
	sync.Mutex
	m map[*Gateway]*parallelSched
}{m: map[*Gateway]*parallelSched{}}

func (g *Gateway) parallelSched() *parallelSched {
	parallelReg.Lock()
	defer parallelReg.Unlock()
	if s, ok := parallelReg.m[g]; ok {
		return s
	}
	s := &parallelSched{
		limit:   g.loadParallelLimit(),
		managed: map[string]bool{},
		reasons: map[string]string{},
		tick:    400 * time.Millisecond,
	}
	parallelReg.m[g] = s
	return s
}

// note records one decision line (capped) so the status page can explain itself.
func (s *parallelSched) note(line string) {
	s.notes = append(s.notes, time.Now().Format("15:04:05")+" "+line)
	if len(s.notes) > 20 {
		s.notes = s.notes[len(s.notes)-20:]
	}
}

func (s *parallelSched) setReason(project, why string) {
	s.reasons[project] = why
	s.note(project + ": " + why)
}

func (s *parallelSched) queuedLocked(p string) bool {
	for _, q := range s.queue {
		if q == p {
			return true
		}
	}
	return false
}

func (s *parallelSched) dropFromQueueLocked(p string) {
	var out []string
	for _, q := range s.queue {
		if q != p {
			out = append(out, q)
		}
	}
	s.queue = out
}

// activeLocked counts managed projects that are really working right now.
// s.mu must be held.
func (s *parallelSched) activeLocked(e *Engine) int {
	n := 0
	for p := range s.managed {
		switch e.State(p).Status {
		case "running", "waiting", "paused":
			n++
		}
	}
	return n
}

// pump starts queued projects while there is a free slot. It is the only place
// that calls Engine.Start, so the cap cannot be broken by two callers at once.
func (g *Gateway) pumpParallel(s *parallelSched) {
	e := g.engine()
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(s.queue) > 0 && s.activeLocked(e) < s.limit {
		p := s.queue[0]
		s.queue = s.queue[1:]
		// it stays on the scheduler's list even when it cannot start, so the
		// status page can show the owner the real reason instead of silence.
		s.managed[p] = true
		switch st := e.State(p).Status; st {
		case "running", "waiting", "paused":
			s.setReason(p, "شغال بالفعل")
			continue
		}
		if ok, why := g.projectStartable(p); !ok {
			s.setReason(p, why)
			continue
		}
		if err := e.Start(p); err != nil {
			s.setReason(p, err.Error())
			continue
		}
		s.setReason(p, "بدأ")
	}
}

// ensureParallelLoop keeps a light supervisor alive while there is queued or
// active work, so a finished project hands its slot to the next one.
func (g *Gateway) ensureParallelLoop(s *parallelSched) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return
	}
	s.running = true
	stop := make(chan struct{})
	s.stopCh = stop
	tick := s.tick
	s.mu.Unlock()

	go func() {
		t := time.NewTicker(tick)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
			}
			g.pumpParallel(s)
			s.mu.Lock()
			idle := len(s.queue) == 0 && s.activeLocked(g.engine()) == 0
			if idle {
				s.running = false
				s.stopCh = nil
				s.mu.Unlock()
				return
			}
			s.mu.Unlock()
		}
	}()
}

// shutdownParallel stops the supervisor and clears the queue (used when the
// owner stops everything, and by tests so no goroutine outlives the gateway).
func (g *Gateway) shutdownParallel(s *parallelSched) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopCh != nil {
		close(s.stopCh)
		s.stopCh = nil
	}
	s.running = false
	s.queue = nil
}

type parallelRow struct {
	Project  string `json:"project"`
	Status   string `json:"status"`
	Item     int    `json:"item"`
	Priority int    `json:"priority"`
	Accepted int    `json:"accepted"`
	Total    int    `json:"total"`
	Pending  int    `json:"pending"`
	Queued   bool   `json:"queued"`
	Reason   string `json:"reason,omitempty"`
}

func (g *Gateway) parallelRowOf(p string, e *Engine, queued bool) parallelRow {
	st := e.State(p)
	row := parallelRow{Project: p, Status: st.Status, Item: st.Item, Priority: g.priorityOf(p), Queued: queued}
	if g.Mem != nil {
		if a, t, err := g.Mem.Progress(p); err == nil {
			row.Accepted, row.Total = a, t
			if t-a > 0 {
				row.Pending = t - a
			}
		}
	}
	return row
}

// parallelStatus builds the payload every endpoint returns.
func (g *Gateway) parallelStatus(s *parallelSched, action string) map[string]any {
	e := g.engine()
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	var names []string
	for p := range s.managed {
		if !seen[p] {
			seen[p] = true
			names = append(names, p)
		}
	}
	for _, p := range s.queue {
		if !seen[p] {
			seen[p] = true
			names = append(names, p)
		}
	}
	sort.Strings(names)
	rows := make([]parallelRow, 0, len(names))
	for _, p := range names {
		row := g.parallelRowOf(p, e, s.queuedLocked(p))
		row.Reason = s.reasons[p]
		rows = append(rows, row)
	}
	return map[string]any{
		"action":   action,
		"limit":    s.limit,
		"active":   s.activeLocked(e),
		"queue":    append([]string{}, s.queue...),
		"projects": rows,
		"notes":    append([]string{}, s.notes...),
	}
}

// POST /api/parallel/start {projects:[...], limit}
// An empty projects list means "everything that is ready, by priority".
func (g *Gateway) handleParallelStart(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Projects []string `json:"projects"`
		Limit    int      `json:"limit"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	s := g.parallelSched()
	for _, p := range in.Projects {
		if !projectNameRe.MatchString(p) {
			writeErr(w, 400, "اسم مشروع غير سليم: "+trunc(p, 40))
			return
		}
	}
	if in.Limit != 0 && (in.Limit < parallelMin || in.Limit > parallelMax) {
		writeErr(w, 400, "الحد الأقصى للتشغيل المتوازي من 1 لـ 4")
		return
	}
	cands := in.Projects
	byPrio := false
	if len(cands) == 0 {
		cands = g.readyProjectsByPriority()
		byPrio = true
		if len(cands) == 0 {
			writeErr(w, 400, "مفيش مشروع جاهز للتشغيل (محتاج مواصفات متوافق عليها وخطة فيها نقاط فاضلة)")
			return
		}
	}
	// only after the request is known to be good, so nothing is half applied
	if in.Limit != 0 {
		if err := g.saveParallelLimit(in.Limit); err != nil {
			writeErr(w, 500, "حفظ الحد فشل: "+err.Error())
			return
		}
		s.mu.Lock()
		s.limit = in.Limit
		s.mu.Unlock()
	}
	s.mu.Lock()
	for _, p := range cands {
		if s.queuedLocked(p) {
			continue
		}
		s.queue = append(s.queue, p)
	}
	s.mu.Unlock()
	g.pumpParallel(s)
	g.ensureParallelLoop(s)
	out := g.parallelStatus(s, "start")
	out["by_priority"] = byPrio
	jsonOut(w, out)
}

// GET /api/parallel/status
func (g *Gateway) handleParallelStatus(w http.ResponseWriter, r *http.Request) {
	jsonOut(w, g.parallelStatus(g.parallelSched(), "status"))
}

// POST /api/parallel/stop {project} or {all:true}
func (g *Gateway) handleParallelStop(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Project string `json:"project"`
		All     bool   `json:"all"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	e := g.engine()
	s := g.parallelSched()
	if in.All {
		e.StopAll()
		g.shutdownParallel(s)
		s.mu.Lock()
		s.setReason("all", "وقفنا كل المشاريع بطلبك")
		s.mu.Unlock()
		g.logDecision("parallel", "وقف كل المشاريع المتوازية", "طلب من الواجهة")
		jsonOut(w, g.parallelStatus(s, "stop-all"))
		return
	}
	if !projectNameRe.MatchString(in.Project) {
		writeErr(w, 400, "اسم المشروع غير سليم")
		return
	}
	e.Stop(in.Project)
	s.mu.Lock()
	s.dropFromQueueLocked(in.Project)
	s.setReason(in.Project, "وقفناه بطلبك")
	s.mu.Unlock()
	jsonOut(w, g.parallelStatus(s, "stop"))
}

// POST /api/parallel/limit {limit}
func (g *Gateway) handleParallelLimit(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Limit int `json:"limit"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	if in.Limit < parallelMin || in.Limit > parallelMax {
		writeErr(w, 400, "الحد الأقصى للتشغيل المتوازي من 1 لـ 4")
		return
	}
	if err := g.saveParallelLimit(in.Limit); err != nil {
		writeErr(w, 500, "حفظ الحد فشل: "+err.Error())
		return
	}
	s := g.parallelSched()
	s.mu.Lock()
	s.limit = in.Limit
	s.mu.Unlock()
	g.logDecision("parallel", "حد التشغيل المتوازي = "+strconv.Itoa(in.Limit), "طلب من الواجهة")
	jsonOut(w, map[string]any{"ok": "اتحفظ", "limit": in.Limit})
}

// registerStream5 wires this stream's endpoints. The integrator adds the call.
func (g *Gateway) registerStream5(mux *http.ServeMux) {
	// item 14: live A/B comparison
	g.regAPI(mux, "/api/ab/run", g.handleABRun)
	g.regAPI(mux, "/api/ab/list", g.handleABList)
	g.regAPI(mux, "/api/ab/models", g.handleABModels)
	// item 24: parallel projects
	g.regAPI(mux, "/api/parallel/start", g.handleParallelStart)
	g.regAPI(mux, "/api/parallel/status", g.handleParallelStatus)
	g.regAPI(mux, "/api/parallel/stop", g.handleParallelStop)
	g.regAPI(mux, "/api/parallel/limit", g.handleParallelLimit)
	// item 25: project priorities
	g.regAPI(mux, "/api/priority/set", g.handlePrioritySet)
	g.regAPI(mux, "/api/priority/list", g.handlePriorityList)
	g.regAPI(mux, "/api/priority/clear", g.handlePriorityClear)
}
