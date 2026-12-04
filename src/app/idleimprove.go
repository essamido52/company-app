package app

// A18 (group 1 #11, order item 8): idle-time improvement. A tool, not something
// that works alone. The rules, all enforced here:
//   - off by default, switched on from Settings only, and only for projects the
//     owner names. Nothing else is ever touched.
//   - it never reads or writes the running program or its data: every path is
//     confined inside projects/<name>/ and the code refuses .git, the backup
//     folder, secrets files and anything that is not a plain text/code file.
//   - it never changes a file without approval per batch: it proposes, shows the
//     exact diff and an impact report, and applies only what the owner approved,
//     byte for byte (never regenerated). Originals are copied first, and a batch
//     can be undone from that copy.
//   - bounded by its own daily request budget; it stops by itself when it is gone.
//   - it does not start while the project runs or while anything waits for the
//     owner (open plan items, an unreviewed batch), and only after the project
//     has been quiet for the idle time he set.
//   - every batch is written to the decisions log with its reason.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type idleCfg struct {
	Enabled     bool     `json:"enabled"`
	Projects    []string `json:"projects"`
	IdleMinutes int      `json:"idle_minutes"`
	DailyBudget int      `json:"daily_budget"`
}

type idleUsage struct {
	Date string `json:"date"`
	Used int    `json:"used"`
}

type idleChange struct {
	Path       string `json:"path"`
	OldHash    string `json:"old_hash"` // "" = a new file
	NewContent string `json:"new_content"`
	Reason     string `json:"reason"`
	Added      int    `json:"added"`
	Removed    int    `json:"removed"`
	Diff       string `json:"diff"`
}

type idleBatch struct {
	ID      string       `json:"id"`
	Project string       `json:"project"`
	Created string       `json:"created"`
	Status  string       `json:"status"` // pending applied rejected stale undone
	Why     string       `json:"why"`
	Report  string       `json:"report"`
	Changes []idleChange `json:"changes"`
	Applied []string     `json:"applied,omitempty"`
}

var idleMu sync.Mutex

const (
	idleMaxFiles   = 3
	idleMaxFileLen = 64 << 10
)

func (g *Gateway) idleCfgFile() string     { return scDataFile(g, "idle-improve.json") }
func (g *Gateway) idleUsageFile() string   { return scDataFile(g, "idle-usage.json") }
func (g *Gateway) idleBatchesFile() string { return scDataFile(g, "idle-batches.json") }

func (g *Gateway) idleLoadCfg() idleCfg {
	var c idleCfg
	_ = readJSON(g.idleCfgFile(), &c)
	if c.IdleMinutes < 5 {
		c.IdleMinutes = 15
	}
	if c.DailyBudget <= 0 {
		c.DailyBudget = 2
	}
	if c.DailyBudget > 10 {
		c.DailyBudget = 10
	}
	return c
}

func (g *Gateway) idleLoadBatches() []idleBatch {
	var b []idleBatch
	_ = readJSON(g.idleBatchesFile(), &b)
	return b
}

func (g *Gateway) idleSaveBatches(b []idleBatch) error {
	if len(b) > 50 {
		b = b[len(b)-50:]
	}
	return writeJSON(g.idleBatchesFile(), b)
}

func (g *Gateway) idleBudgetLeft(now time.Time) int {
	var u idleUsage
	_ = readJSON(g.idleUsageFile(), &u)
	if u.Date != now.Format("2006-01-02") {
		u = idleUsage{Date: now.Format("2006-01-02")}
	}
	return g.idleLoadCfg().DailyBudget - u.Used
}

func (g *Gateway) idleSpend(now time.Time) {
	var u idleUsage
	_ = readJSON(g.idleUsageFile(), &u)
	if u.Date != now.Format("2006-01-02") {
		u = idleUsage{Date: now.Format("2006-01-02")}
	}
	u.Used++
	_ = writeJSON(g.idleUsageFile(), u)
}

// idleProjectBusy: the project runs, or something waits for the owner.
func (g *Gateway) idleProjectBusy(project string) (bool, string) {
	switch g.engine().State(project).Status {
	case "running", "paused", "waiting", "blocked":
		return true, "المشروع شغال أو واقف مستني"
	}
	if g.Mem != nil {
		if items, err := g.Mem.Ledger(project); err == nil {
			for _, it := range items {
				if it.Status != "accepted" {
					return true, "في بنود في الخطة لسه مخلصتش"
				}
			}
		}
	}
	for _, b := range g.idleLoadBatches() {
		if b.Project == project && b.Status == "pending" {
			return true, "في دفعة اقتراحات مستنية موافقتك"
		}
	}
	return false, ""
}

// idleLastActivity is the newest of: a file change in the project (not our
// backups or .git) and the last chat message.
func (g *Gateway) idleLastActivity(project string) time.Time {
	var last time.Time
	root := g.projectPath(project)
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() && (info.Name() == ".git" || info.Name() == ".zaynox-backups" || info.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if info.ModTime().After(last) {
			last = info.ModTime()
		}
		return nil
	})
	if g.Mem != nil {
		for _, m := range g.chatMsgRows(project) {
			if t, err := time.Parse(time.RFC3339, m.Ts); err == nil && t.After(last) {
				last = t
			}
		}
	}
	return last
}

func idleProjectAllowed(c idleCfg, project string) bool {
	for _, p := range c.Projects {
		if p == project {
			return true
		}
	}
	return false
}

// idleCanStart is every start rule in one place. The reason is for the log/UI.
func (g *Gateway) idleCanStart(project string, now time.Time, manual bool) (bool, string) {
	c := g.idleLoadCfg()
	if !c.Enabled {
		return false, "التحسين وقت الفراغ مقفول"
	}
	if !idleProjectAllowed(c, project) {
		return false, "المشروع مش في قايمة المشاريع المسموحة"
	}
	if g.idleBudgetLeft(now) <= 0 {
		return false, "ميزانية الطلبات اليومية للتحسين خلصت"
	}
	if busy, why := g.idleProjectBusy(project); busy {
		return false, why
	}
	if !manual {
		if la := g.idleLastActivity(project); !la.IsZero() && now.Sub(la) < time.Duration(c.IdleMinutes)*time.Minute {
			return false, "المشروع لسه مش فاضي بالقدر الكافي"
		}
	}
	return true, ""
}

// idleLLM is the model call; tests replace it so no real request is spent.
var idleLLM = func(ctx context.Context, g *Gateway, prompt string) (string, error) {
	out, _, err := g.chatLLM(ctx, "auto", "", []Msg{{Role: "user", Content: prompt}})
	return out, err
}

func idleSkipDir(name string) bool {
	return name == ".git" || name == ".zaynox-backups" || name == "node_modules" || strings.HasPrefix(name, ".")
}

func idleAllowedFile(rel string) bool {
	for _, el := range strings.Split(rel, "/") {
		if idleSkipDir(el) {
			return false
		}
	}
	base := strings.ToLower(filepath.Base(rel))
	if strings.HasPrefix(base, ".") || strings.Contains(base, "secret") || strings.Contains(base, "password") || strings.Contains(base, "token") || strings.Contains(base, "key") {
		return false
	}
	ext := strings.ToLower(filepath.Ext(rel))
	if ext == ".env" || ext == ".log" {
		return false
	}
	return isTextFile(rel)
}

// idleSnapshotFiles lists a few small text files so the model sees the project.
func (g *Gateway) idleSnapshotFiles(project string) []string {
	root := g.projectPath(project)
	var out []string
	total := 0
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || len(out) >= 8 || total > 30<<10 {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if info.IsDir() {
			if rel != "." && idleSkipDir(info.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if info.Size() > 20<<10 || !idleAllowedFile(rel) {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		total += len(b)
		out = append(out, "### "+rel+"\n"+string(b))
		return nil
	})
	return out
}

// idleLineDiff is a small LCS diff, enough to show the owner exactly what changes.
func idleLineDiff(oldS, newS string) (diff string, added, removed int) {
	a := strings.Split(oldS, "\n")
	b := strings.Split(newS, "\n")
	if len(a) > 3000 || len(b) > 3000 {
		return "(الملف كبير أوي لعرض الفرق سطر بسطر)", 0, 0
	}
	dp := make([][]int, len(a)+1)
	for i := range dp {
		dp[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	var sb strings.Builder
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] == b[j]:
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			sb.WriteString("- " + a[i] + "\n")
			removed++
			i++
		default:
			sb.WriteString("+ " + b[j] + "\n")
			added++
			j++
		}
	}
	for ; i < len(a); i++ {
		sb.WriteString("- " + a[i] + "\n")
		removed++
	}
	for ; j < len(b); j++ {
		sb.WriteString("+ " + b[j] + "\n")
		added++
	}
	return sb.String(), added, removed
}

// idleBuildChanges validates what the model proposed against every rule.
func (g *Gateway) idleBuildChanges(project string, raw []struct{ Path, Content, Reason string }) ([]idleChange, []string) {
	root := g.projectPath(project)
	var out []idleChange
	var skipped []string
	for _, r := range raw {
		if len(out) >= idleMaxFiles {
			skipped = append(skipped, r.Path+": أكتر من "+fmt.Sprint(idleMaxFiles)+" ملفات في الدفعة")
			continue
		}
		rel, err := confineRel(r.Path)
		if err != nil || !idleAllowedFile(rel) {
			skipped = append(skipped, r.Path+": مسار أو نوع ملف غير مسموح")
			continue
		}
		if len(r.Content) == 0 || len(r.Content) > idleMaxFileLen {
			skipped = append(skipped, r.Path+": محتوى فاضي أو أكبر من الحد")
			continue
		}
		full, err := confinePath(root, rel)
		if err != nil {
			skipped = append(skipped, r.Path+": خارج المشروع")
			continue
		}
		oldB, rerr := os.ReadFile(full)
		old := ""
		oldHash := ""
		if rerr == nil {
			old = string(oldB)
			oldHash = sha(oldB)
		} else if !os.IsNotExist(rerr) {
			skipped = append(skipped, r.Path+": مقدرتش أقراه")
			continue
		}
		if old == r.Content {
			continue
		}
		d, a, rm := idleLineDiff(old, r.Content)
		out = append(out, idleChange{Path: rel, OldHash: oldHash, NewContent: r.Content, Reason: strings.TrimSpace(r.Reason), Added: a, Removed: rm, Diff: d})
	}
	return out, skipped
}

func idleReport(ch []idleChange, skipped []string) string {
	a, r, nw := 0, 0, 0
	for _, c := range ch {
		a += c.Added
		r += c.Removed
		if c.OldHash == "" {
			nw++
		}
	}
	s := fmt.Sprintf("تقرير الأثر: %d ملف (%d جديد)، +%d سطر و -%d سطر. مفيش ملف بيتمسح. كله جوه فولدر المشروع. الاختبارات ماتشغّلتش تلقائي. نسخة من الأصل بتتحفظ قبل التطبيق وتقدر ترجع منها.", len(ch), nw, a, r)
	if len(skipped) > 0 {
		s += " اتخطّيت: " + strings.Join(skipped, " | ")
	}
	return s
}

// idleGenerate makes one batch for one project. It costs one request from the
// daily budget and is refused by idleCanStart when any rule is not met.
func (g *Gateway) idleGenerate(ctx context.Context, project string, now time.Time, manual bool) (*idleBatch, error) {
	idleMu.Lock()
	defer idleMu.Unlock()
	if ok, why := g.idleCanStart(project, now, manual); !ok {
		return nil, errors.New(why)
	}
	files := g.idleSnapshotFiles(project)
	if len(files) == 0 {
		return nil, errors.New("مفيش ملفات نصية أقترح عليها")
	}
	g.idleSpend(now) // the request is spent before the call: a failing model still counts
	prompt := "راجع ملفات المشروع ده واقترح لحد " + fmt.Sprint(idleMaxFiles) + " تحسينات صغيرة وآمنة (أخطاء واضحة، وضوح الكود، اختبار ناقص). ممنوع الحذف أو تغيير سلوك البرنامج المقصود. رجّع JSON بس: مصفوفة من {\"path\":\"المسار النسبي\",\"content\":\"المحتوى الكامل الجديد للملف\",\"reason\":\"السبب بجملة\"}. لو مفيش حاجة تستاهل رجّع [].\n\n" + strings.Join(files, "\n\n")
	out, err := idleLLM(ctx, g, prompt)
	if err != nil {
		return nil, errors.New("الموديل مردّش: " + err.Error())
	}
	i, j := strings.Index(out, "["), strings.LastIndex(out, "]")
	if i < 0 || j < i {
		return nil, errors.New("رد الموديل مش JSON مفهوم")
	}
	var raw []struct{ Path, Content, Reason string }
	if err := json.Unmarshal([]byte(out[i:j+1]), &raw); err != nil {
		return nil, errors.New("رد الموديل مش JSON مفهوم")
	}
	ch, skipped := g.idleBuildChanges(project, raw)
	if len(ch) == 0 {
		g.logDecision("idle", "دفعة تحسين فاضية في "+project, "الموديل ماقترحش حاجة تعدّي قواعد الأمان")
		return nil, errors.New("مفيش اقتراحات صالحة المرة دي")
	}
	b := idleBatch{ID: fmt.Sprint(now.UnixNano()), Project: project, Created: now.Format("2006-01-02 15:04"), Status: "pending",
		Why: "المشروع كان فاضي ومفيش حاجة مستنية، والتحسين وقت الفراغ مفعّل", Report: idleReport(ch, skipped), Changes: ch}
	all := append(g.idleLoadBatches(), b)
	if err := g.idleSaveBatches(all); err != nil {
		return nil, err
	}
	g.logDecision("idle", "اتولّدت دفعة اقتراحات "+b.ID+" لمشروع "+project+" ("+fmt.Sprint(len(ch))+" ملف) مستنية موافقة", b.Why)
	return &b, nil
}

func (g *Gateway) idleFind(all []idleBatch, id string) int {
	for i := range all {
		if all[i].ID == id {
			return i
		}
	}
	return -1
}

// idleApply writes exactly the approved changes. paths empty = all of them.
func (g *Gateway) idleApply(id string, paths []string) (*idleBatch, error) {
	idleMu.Lock()
	defer idleMu.Unlock()
	all := g.idleLoadBatches()
	k := g.idleFind(all, id)
	if k < 0 {
		return nil, errors.New("الدفعة مش موجودة")
	}
	b := &all[k]
	if b.Status != "pending" {
		return nil, errors.New("الدفعة دي اتقفلت قبل كده (" + b.Status + ")")
	}
	switch g.engine().State(b.Project).Status {
	case "running", "paused", "waiting", "blocked":
		return nil, errors.New("المشروع شغال دلوقتي. استنى لما يخلص وبعدين وافق.")
	}
	want := map[string]bool{}
	for _, p := range paths {
		want[p] = true
	}
	root := g.projectPath(b.Project)
	var todo []idleChange
	for _, c := range b.Changes {
		if len(want) > 0 && !want[c.Path] {
			continue
		}
		full, err := confinePath(root, c.Path)
		if err != nil || !idleAllowedFile(c.Path) {
			return nil, errors.New("مسار غير مسموح: " + c.Path)
		}
		cur, rerr := os.ReadFile(full)
		curHash := ""
		if rerr == nil {
			curHash = sha(cur)
		}
		if curHash != c.OldHash {
			b.Status = "stale"
			_ = g.idleSaveBatches(all)
			g.logDecision("idle", "دفعة "+b.ID+" اتلغت: الملف "+c.Path+" اتغيّر بعد الاقتراح", "مش بنطبّق فرق على نسخة مختلفة عن اللي اتعرضت عليك")
			return nil, errors.New("الملف " + c.Path + " اتغيّر بعد الاقتراح. الدفعة اتلغت، مفيش حاجة اتطبقت.")
		}
		todo = append(todo, c)
	}
	if len(todo) == 0 {
		return nil, errors.New("مفيش ملفات متحددة للتطبيق")
	}
	bk := filepath.Join(root, ".zaynox-backups", "idle-"+b.ID)
	for _, c := range todo { // copy every original first, then write
		full, _ := confinePath(root, c.Path)
		if c.OldHash != "" {
			orig, _ := os.ReadFile(full)
			dst := filepath.Join(bk, filepath.FromSlash(c.Path))
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil || os.WriteFile(dst, orig, 0o644) != nil {
				return nil, errors.New("مقدرتش أحفظ نسخة من الأصل، فمفيش حاجة اتطبقت")
			}
		}
	}
	for _, c := range todo {
		full, _ := confinePath(root, c.Path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(full, []byte(c.NewContent), 0o644); err != nil {
			return nil, errors.New("فشلت الكتابة في " + c.Path + ": " + err.Error())
		}
		b.Applied = append(b.Applied, c.Path)
	}
	b.Status = "applied"
	_ = g.idleSaveBatches(all)
	g.logDecision("idle", "اتطبقت دفعة "+b.ID+" على "+b.Project+": "+strings.Join(b.Applied, ", "), "موافقة المالك على الدفعة (نسخة الأصل في .zaynox-backups/idle-"+b.ID+")")
	return b, nil
}

func (g *Gateway) idleReject(id string) error {
	idleMu.Lock()
	defer idleMu.Unlock()
	all := g.idleLoadBatches()
	k := g.idleFind(all, id)
	if k < 0 || all[k].Status != "pending" {
		return errors.New("الدفعة مش موجودة أو اتقفلت")
	}
	all[k].Status = "rejected"
	g.logDecision("idle", "رفض دفعة "+id+" ("+all[k].Project+")", "قرار المالك")
	return g.idleSaveBatches(all)
}

// idleUndo puts the originals back. A file the batch created is moved into the
// backup folder, never deleted.
func (g *Gateway) idleUndo(id string) error {
	idleMu.Lock()
	defer idleMu.Unlock()
	all := g.idleLoadBatches()
	k := g.idleFind(all, id)
	if k < 0 || all[k].Status != "applied" {
		return errors.New("الدفعة مش متطبقة")
	}
	switch g.engine().State(all[k].Project).Status {
	case "running", "paused", "waiting", "blocked":
		return errors.New("المشروع شغال دلوقتي. استنى لما يخلص.")
	}
	b := &all[k]
	root := g.projectPath(b.Project)
	bk := filepath.Join(root, ".zaynox-backups", "idle-"+b.ID)
	for _, c := range b.Changes {
		applied := false
		for _, p := range b.Applied {
			if p == c.Path {
				applied = true
			}
		}
		if !applied {
			continue
		}
		full, err := confinePath(root, c.Path)
		if err != nil {
			continue
		}
		if c.OldHash == "" {
			dst := filepath.Join(bk, "created", filepath.FromSlash(c.Path))
			_ = os.MkdirAll(filepath.Dir(dst), 0o755)
			_ = os.Rename(full, dst)
			continue
		}
		orig, err := os.ReadFile(filepath.Join(bk, filepath.FromSlash(c.Path)))
		if err != nil {
			return errors.New("نسخة الأصل ناقصة لـ " + c.Path)
		}
		if err := os.WriteFile(full, orig, 0o644); err != nil {
			return err
		}
	}
	b.Status = "undone"
	g.logDecision("idle", "رجوع عن دفعة "+id+" ("+b.Project+")", "قرار المالك")
	return g.idleSaveBatches(all)
}

// idleTick is one pass of the background loop.
func (g *Gateway) idleTick(now time.Time) {
	c := g.idleLoadCfg()
	if !c.Enabled {
		return
	}
	for _, p := range c.Projects {
		if ok, _ := g.idleCanStart(p, now, false); !ok {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
		_, _ = g.idleGenerate(ctx, p, now, false)
		cancel()
	}
}

func (g *Gateway) idleLoop() {
	for {
		time.Sleep(5 * time.Minute)
		g.idleTick(time.Now())
	}
}

func (g *Gateway) registerIdleImprove(mux *http.ServeMux) {
	g.regAPI(mux, "/api/idle/config", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			var in idleCfg
			if !readJSONBody(w, r, &in) {
				return
			}
			var ps []string
			for _, p := range in.Projects {
				p = strings.TrimSpace(p)
				if p == "" {
					continue
				}
				if !scValidProject(p) {
					writeErr(w, 400, "اسم مشروع غير سليم: "+p)
					return
				}
				if _, err := os.Stat(g.projectPath(p)); err != nil {
					writeErr(w, 404, "مفيش مشروع بالاسم "+p)
					return
				}
				ps = append(ps, p)
			}
			sort.Strings(ps)
			in.Projects = ps
			if err := writeJSON(g.idleCfgFile(), in); err != nil {
				writeErr(w, 500, "مقدرتش أحفظ")
				return
			}
			g.logDecision("idle", fmt.Sprintf("إعدادات التحسين وقت الفراغ: enabled=%v مشاريع=%v", in.Enabled, in.Projects), "قرار المالك من الإعدادات")
		}
		c := g.idleLoadCfg()
		if c.Projects == nil {
			c.Projects = []string{}
		}
		jsonOut(w, map[string]any{"ok": true, "config": c, "budget_left": g.idleBudgetLeft(time.Now())})
	})
	g.regAPI(mux, "/api/idle/batches", func(w http.ResponseWriter, r *http.Request) {
		b := g.idleLoadBatches()
		if b == nil {
			b = []idleBatch{}
		}
		jsonOut(w, map[string]any{"ok": true, "batches": b})
	})
	g.regAPI(mux, "/api/idle/propose", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Project string `json:"project"`
		}
		if !readJSONBody(w, r, &in) || !g.okProject(w, in.Project) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 150*time.Second)
		defer cancel()
		b, err := g.idleGenerate(ctx, in.Project, time.Now(), true)
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		jsonOut(w, map[string]any{"ok": true, "batch": b})
	})
	g.regAPI(mux, "/api/idle/approve", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID    string   `json:"id"`
			Paths []string `json:"paths"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		b, err := g.idleApply(in.ID, in.Paths)
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		jsonOut(w, map[string]any{"ok": true, "batch": b})
	})
	g.regAPI(mux, "/api/idle/reject", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID string `json:"id"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		if err := g.idleReject(in.ID); err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		jsonOut(w, map[string]any{"ok": true})
	})
	g.regAPI(mux, "/api/idle/undo", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID string `json:"id"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		if err := g.idleUndo(in.ID); err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		jsonOut(w, map[string]any{"ok": true})
	})
}
