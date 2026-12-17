package app

// Phase 4: project memory. SQLite (pure Go, one file) holds the plan ledger, checkpoints,
// file index, "already read" hashes and the lessons database. Nothing here uses a model.

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Memory struct {
	DB   *sql.DB
	Root string // app root (data/ lives under it)
}

const schema = `
CREATE TABLE IF NOT EXISTS plan_items(
  project TEXT NOT NULL, num INTEGER NOT NULL, phase TEXT, step TEXT, text TEXT NOT NULL, text_hash TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'pending', gates_passed TEXT NOT NULL DEFAULT '', updated TEXT NOT NULL,
  PRIMARY KEY(project,num));
CREATE TABLE IF NOT EXISTS checkpoints(
  id INTEGER PRIMARY KEY AUTOINCREMENT, project TEXT NOT NULL, ts TEXT NOT NULL, item INTEGER, note TEXT, state TEXT);
CREATE TABLE IF NOT EXISTS files(
  project TEXT NOT NULL, path TEXT NOT NULL, hash TEXT NOT NULL, size INTEGER, indexed TEXT NOT NULL,
  PRIMARY KEY(project,path));
CREATE TABLE IF NOT EXISTS symbols(
  project TEXT NOT NULL, path TEXT NOT NULL, name TEXT NOT NULL, kind TEXT, start_line INTEGER, end_line INTEGER);
CREATE INDEX IF NOT EXISTS sym_idx ON symbols(project,path,name);
CREATE TABLE IF NOT EXISTS reads(
  project TEXT NOT NULL, path TEXT NOT NULL, hash TEXT NOT NULL, ts TEXT NOT NULL, PRIMARY KEY(project,path));
CREATE TABLE IF NOT EXISTS events(
  id INTEGER PRIMARY KEY AUTOINCREMENT, project TEXT NOT NULL, ts TEXT NOT NULL, kind TEXT, role TEXT, model TEXT, item INTEGER, text TEXT);
CREATE INDEX IF NOT EXISTS ev_idx ON events(project,id);
CREATE TABLE IF NOT EXISTS chat_msgs(
  id INTEGER PRIMARY KEY AUTOINCREMENT, project TEXT NOT NULL, ts TEXT NOT NULL, who TEXT NOT NULL, text TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS lessons(
  id INTEGER PRIMARY KEY AUTOINCREMENT, ts TEXT NOT NULL, category TEXT, cause TEXT NOT NULL, signature TEXT,
  fix TEXT, rule TEXT, uses INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS pageviews(
  id INTEGER PRIMARY KEY AUTOINCREMENT, project TEXT NOT NULL, path TEXT NOT NULL, ts TEXT NOT NULL, kind TEXT, visitor TEXT);
CREATE INDEX IF NOT EXISTS pv_idx ON pageviews(project,path);
CREATE TABLE IF NOT EXISTS scroll_stops(
  id INTEGER PRIMARY KEY AUTOINCREMENT, project TEXT NOT NULL, path TEXT NOT NULL, ts TEXT NOT NULL,
  pct INTEGER NOT NULL, visitor TEXT);
CREATE INDEX IF NOT EXISTS ss_idx ON scroll_stops(project,path);
`

func OpenMemory(root string) (*Memory, error) {
	dir := filepath.Join(root, "data")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	// WAL + NORMAL: durable against an app crash, and one commit does not fsync on
	// every write (on Windows that made a 2000-row write take seconds).
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "app.db")+"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	// 216: an older database already has pageviews without the visitor column. The
	// ALTER fails when the column is there, which is exactly what we want on a fresh
	// one, so the error is ignored on purpose.
	db.Exec(`ALTER TABLE pageviews ADD COLUMN visitor TEXT`)
	// z273: الرد المقطوع بيتحفظ وهو معلّم إنه مقطوع. العمود فاضي = رد كامل،
	// وقيمته سبب القطع (length مثلاً). من غير كده الرد الناقص بيتقرا كامل.
	db.Exec(`ALTER TABLE chat_msgs ADD COLUMN trunc TEXT`)
	return &Memory{DB: db, Root: root}, nil
}

func (m *Memory) Close() error {
	if !m.ready() {
		return nil
	}
	return m.DB.Close()
}

// ready reports whether this store can actually be used. 169: the program crashed with a
// nil pointer because a Memory existed while its database did not, and every caller only
// checked the Memory for nil. A store without a database answers "nothing" instead of
// taking the whole program down.
func (m *Memory) ready() bool { return m != nil && m.DB != nil }

// errNoDB is what a store without a database answers: an error the caller already handles,
// never a panic on a background goroutine.
var errNoDB = errors.New("قاعدة البيانات مش مفتوحة")

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func sha(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// ---------------------------------------------------------------- plan ledger

type PlanItem struct {
	Num    int    `json:"num"`
	Phase  string `json:"phase"`
	Step   string `json:"step"`
	Text   string `json:"text"`
	Status string `json:"status"`
	Gates  string `json:"gates_passed"`
}

var bulletRe = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)]|[١-٩][٠-٩]*[.)])\s+(.*\S)\s*$`)
var headRe = regexp.MustCompile(`^(#{1,6})\s+(.*\S)\s*$`)

// ImportPlan splits a plan (markdown) into numbered items by plain code: every bullet or
// numbered line is one item, and keeps its full text. Headings give phase (level 1-2) and step.
// Re-importing keeps the status of items whose text did not change and resets changed ones.
func (m *Memory) ImportPlan(project, md string) (added, kept, changed int, err error) {
	if !m.ready() {
		return 0, 0, 0, errNoDB
	}

	md = mergeNonCodePlan(md) // a plan item that asks for no code would stop the run
	tx, err := m.DB.Begin()
	if err != nil {
		return
	}
	defer tx.Rollback()
	phase, step := "", ""
	num := 0
	for _, line := range strings.Split(md, "\n") {
		if h := headRe.FindStringSubmatch(line); h != nil {
			if len(h[1]) <= 2 {
				phase, step = h[2], ""
			} else {
				step = h[2]
			}
			continue
		}
		b := bulletRe.FindStringSubmatch(line)
		if b == nil {
			continue
		}
		num++
		th := sha([]byte(b[1]))
		var oldHash string
		qerr := tx.QueryRow(`SELECT text_hash FROM plan_items WHERE project=? AND num=?`, project, num).Scan(&oldHash)
		switch {
		case errors.Is(qerr, sql.ErrNoRows):
			_, err = tx.Exec(`INSERT INTO plan_items(project,num,phase,step,text,text_hash,updated) VALUES(?,?,?,?,?,?,?)`, project, num, phase, step, b[1], th, now())
			added++
		case qerr != nil:
			return 0, 0, 0, qerr
		case oldHash == th:
			_, err = tx.Exec(`UPDATE plan_items SET phase=?,step=? WHERE project=? AND num=?`, phase, step, project, num)
			kept++
		default:
			_, err = tx.Exec(`UPDATE plan_items SET phase=?,step=?,text=?,text_hash=?,status='pending',gates_passed='',updated=? WHERE project=? AND num=?`, phase, step, b[1], th, now(), project, num)
			changed++
		}
		if err != nil {
			return
		}
	}
	// items beyond the new plan length are removed
	if _, err = tx.Exec(`DELETE FROM plan_items WHERE project=? AND num>?`, project, num); err != nil {
		return
	}
	err = tx.Commit()
	return
}

var validStatus = map[string]bool{"pending": true, "implemented": true, "checked": true, "accepted": true}

// SetStatus moves an item between states. "accepted" can only be set by Accept(), never here.
func (m *Memory) SetStatus(project string, num int, status string) error {
	if !m.ready() {
		return errNoDB
	}

	if !validStatus[status] || status == "accepted" {
		return fmt.Errorf("حالة غير مسموحة: %s", status)
	}
	r, err := m.DB.Exec(`UPDATE plan_items SET status=?,updated=? WHERE project=? AND num=?`, status, now(), project, num)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return errors.New("النقطة مش موجودة")
	}
	return nil
}

// Accept marks an item done only when the program passes the list of gates that passed
// and at least requiredGates of them. A model saying "done" never reaches here.
func (m *Memory) Accept(project string, num int, passed []string, requiredGates int) error {
	if requiredGates < 0 {
		requiredGates = 1
	}
	// 179: صفر معناها «النقطة دي مالهاش فحص بطبيعتها» (ملف إعدادات زي go.mod)،
	// والقاعدة القديمة كانت بترفعها لواحد فبتخلّي النقطة مستحيلة. أي قيمة سالبة
	// (أو مفيش قيمة) لسه بتتعامل كـ١، عشان مفيش نقطة كود تتقبل من غير فحص.
	uniq := map[string]bool{}
	for _, g := range passed {
		if g = strings.TrimSpace(g); g != "" {
			uniq[g] = true
		}
	}
	if len(uniq) < requiredGates {
		return fmt.Errorf("النقطة %d ما تتقبلش: الفحوص اللي عدت %d والمطلوب %d", num, len(uniq), requiredGates)
	}
	var names []string
	for g := range uniq {
		names = append(names, g)
	}
	sort.Strings(names)
	r, err := m.DB.Exec(`UPDATE plan_items SET status='accepted',gates_passed=?,updated=? WHERE project=? AND num=?`, strings.Join(names, ","), now(), project, num)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return errors.New("النقطة مش موجودة")
	}
	return nil
}

func (m *Memory) Ledger(project string) ([]PlanItem, error) {
	if !m.ready() {
		return nil, errNoDB
	}

	rows, err := m.DB.Query(`SELECT num,phase,step,text,status,gates_passed FROM plan_items WHERE project=? ORDER BY num`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PlanItem
	for rows.Next() {
		var p PlanItem
		if err := rows.Scan(&p.Num, &p.Phase, &p.Step, &p.Text, &p.Status, &p.Gates); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// NextItems returns the first n items that are not accepted yet (what to work on / resume at).
func (m *Memory) NextItems(project string, n int) ([]PlanItem, error) {
	if !m.ready() {
		return nil, errNoDB
	}

	all, err := m.Ledger(project)
	if err != nil {
		return nil, err
	}
	var out []PlanItem
	for _, p := range all {
		if p.Status != "accepted" && p.Status != "failed" { // a failed item never blocks the rest
			out = append(out, p)
			if len(out) == n {
				break
			}
		}
	}
	return out, nil
}

// Progress returns accepted and total counts.
func (m *Memory) Progress(project string) (accepted, total int, err error) {
	if !m.ready() {
		return 0, 0, errNoDB
	}

	err = m.DB.QueryRow(`SELECT COALESCE(SUM(status='accepted'),0), COUNT(*) FROM plan_items WHERE project=?`, project).Scan(&accepted, &total)
	return
}

// Skipped finds items marked implemented/checked/accepted that come after a still-pending item:
// the model jumped over something. The program sends the model back to those items.
func (m *Memory) Skipped(project string) ([]PlanItem, error) {
	all, err := m.Ledger(project)
	if err != nil {
		return nil, err
	}
	lastTouched := 0
	for _, p := range all {
		if p.Status != "pending" {
			lastTouched = p.Num
		}
	}
	var out []PlanItem
	for _, p := range all {
		if p.Num < lastTouched && p.Status == "pending" {
			out = append(out, p)
		}
	}
	return out, nil
}

// ---------------------------------------------------------------- checkpoints

type Checkpoint struct {
	ID    int64  `json:"id"`
	TS    string `json:"ts"`
	Item  int    `json:"item"`
	Note  string `json:"note"`
	State string `json:"state"`
}

func (m *Memory) SaveCheckpoint(project string, item int, note, state string) (int64, error) {
	r, err := m.DB.Exec(`INSERT INTO checkpoints(project,ts,item,note,state) VALUES(?,?,?,?,?)`, project, now(), item, note, state)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

func (m *Memory) LatestCheckpoint(project string) (*Checkpoint, error) {
	var c Checkpoint
	err := m.DB.QueryRow(`SELECT id,ts,item,COALESCE(note,''),COALESCE(state,'') FROM checkpoints WHERE project=? ORDER BY id DESC LIMIT 1`, project).Scan(&c.ID, &c.TS, &c.Item, &c.Note, &c.State)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &c, err
}

// ---------------------------------------------------------------- file index

var skipDirs = map[string]bool{".git": true, "node_modules": true, "vendor": true, "__pycache__": true, "dist": true, "build": true, ".venv": true}

type symPattern struct {
	re   *regexp.Regexp
	kind string
}

var symPatterns = map[string][]symPattern{
	".go":  {{regexp.MustCompile(`^func\s+(?:\([^)]*\)\s*)?([A-Za-z_]\w*)`), "func"}, {regexp.MustCompile(`^type\s+([A-Za-z_]\w*)`), "type"}},
	".py":  {{regexp.MustCompile(`^\s*def\s+([A-Za-z_]\w*)`), "func"}, {regexp.MustCompile(`^\s*class\s+([A-Za-z_]\w*)`), "class"}},
	".js":  jsPatterns,
	".jsx": jsPatterns,
	".ts":  jsPatterns,
	".tsx": jsPatterns,
	".md":  {{regexp.MustCompile(`^#{1,6}\s+(.*\S)`), "section"}},
	".java": {{regexp.MustCompile(`^\s*(?:public|private|protected|static|final|abstract|\s)*(?:class|interface|enum)\s+([A-Za-z_]\w*)`), "class"},
		{regexp.MustCompile(`^\s*(?:public|private|protected|static|final|\s)+[\w<>\[\],\s]+\s+([A-Za-z_]\w*)\s*\([^;]*\)\s*(?:throws [\w, .]+)?\s*\{`), "func"}},
	".rs": {{regexp.MustCompile(`^\s*(?:pub\s+)?fn\s+([A-Za-z_]\w*)`), "func"}, {regexp.MustCompile(`^\s*(?:pub\s+)?(?:struct|enum|trait)\s+([A-Za-z_]\w*)`), "type"}},
	".cs": {{regexp.MustCompile(`^\s*(?:public|private|protected|internal|static|\s)*(?:class|interface|struct|enum)\s+([A-Za-z_]\w*)`), "class"}},
}

var jsPatterns = []symPattern{
	{regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?function\*?\s+([A-Za-z_$][\w$]*)`), "func"},
	{regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?class\s+([A-Za-z_$][\w$]*)`), "class"},
	{regexp.MustCompile(`^\s*(?:export\s+)?const\s+([A-Za-z_$][\w$]*)\s*=\s*(?:async\s*)?(?:\([^)]*\)|[A-Za-z_$][\w$]*)\s*=>`), "func"},
}

// IndexProject scans dir, stores hash + symbol table (name, kind, line range) per file.
// Symbol ranges run from the symbol line to the line before the next symbol (or end of file).
func (m *Memory) IndexProject(project, dir string) (files int, err error) {
	tx, err := m.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	tx.Exec(`DELETE FROM files WHERE project=?`, project)
	tx.Exec(`DELETE FROM symbols WHERE project=?`, project)
	err = filepath.WalkDir(dir, func(p string, d os.DirEntry, werr error) error {
		if d != nil && scLinkType(d.Type()) { // never read through a symlink or junction
			return nil
		}
		if werr != nil {
			return werr
		}
		if d.IsDir() {
			if skipDirs[d.Name()] && p != dir {
				return filepath.SkipDir
			}
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		if len(b) > 4<<20 || strings.IndexByte(string(b[:min(len(b), 4096)]), 0) >= 0 {
			return nil // too big or binary
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		if _, e := tx.Exec(`INSERT INTO files(project,path,hash,size,indexed) VALUES(?,?,?,?,?)`, project, rel, sha(b), len(b), now()); e != nil {
			return e
		}
		files++
		pats := symPatterns[strings.ToLower(filepath.Ext(p))]
		if pats == nil {
			return nil
		}
		type hit struct {
			name, kind string
			line       int
		}
		var hits []hit
		lines := strings.Split(string(b), "\n")
		for i, l := range lines {
			for _, sp := range pats {
				if mm := sp.re.FindStringSubmatch(l); mm != nil {
					hits = append(hits, hit{mm[1], sp.kind, i + 1})
					break
				}
			}
		}
		for i, h := range hits {
			end := len(lines)
			if i+1 < len(hits) {
				end = hits[i+1].line - 1
			}
			if _, e := tx.Exec(`INSERT INTO symbols(project,path,name,kind,start_line,end_line) VALUES(?,?,?,?,?,?)`, project, rel, h.name, h.kind, h.line, end); e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return files, tx.Commit()
}

type Symbol struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

func (m *Memory) Symbols(project, path string) ([]Symbol, error) {
	q := `SELECT path,name,kind,start_line,end_line FROM symbols WHERE project=?`
	args := []any{project}
	if path != "" {
		q += ` AND path=?`
		args = append(args, path)
	}
	rows, err := m.DB.Query(q+` ORDER BY path,start_line`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Symbol
	for rows.Next() {
		var s Symbol
		if err := rows.Scan(&s.Path, &s.Name, &s.Kind, &s.Start, &s.End); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// GetChunk returns the exact, complete source text of one symbol (never a summary).
// The path is checked to stay inside dir.
func (m *Memory) GetChunk(project, dir, path, name string) (string, error) {
	full, err := safeJoin(dir, path)
	if err != nil {
		return "", err
	}
	var s, e int
	if err := m.DB.QueryRow(`SELECT start_line,end_line FROM symbols WHERE project=? AND path=? AND name=? ORDER BY start_line LIMIT 1`, project, path, name).Scan(&s, &e); err != nil {
		return "", errors.New("الرمز مش موجود في الفهرس")
	}
	b, err := os.ReadFile(full)
	if err != nil {
		return "", err
	}
	lines := strings.Split(string(b), "\n")
	if s < 1 || e > len(lines) || s > e {
		return "", errors.New("الفهرس قديم، أعد الفهرسة")
	}
	return strings.Join(lines[s-1:e], "\n"), nil
}

func safeJoin(dir, rel string) (string, error) {
	return confinePath(dir, rel) // lexical rules, UNC/drive/ADS, links and junctions: see confine.go
}

// NeedsRead says whether the model must read this file (never read, or content changed since).
// MarkRead records the current hash so an unchanged file is not sent again.
func (m *Memory) NeedsRead(project, dir, path string) (bool, error) {
	full, err := safeJoin(dir, path)
	if err != nil {
		return false, err
	}
	b, err := os.ReadFile(full)
	if err != nil {
		return false, err
	}
	var h string
	err = m.DB.QueryRow(`SELECT hash FROM reads WHERE project=? AND path=?`, project, path).Scan(&h)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return h != sha(b), nil
}

func (m *Memory) MarkRead(project, dir, path string) error {
	full, err := safeJoin(dir, path)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(full)
	if err != nil {
		return err
	}
	_, err = m.DB.Exec(`INSERT INTO reads(project,path,hash,ts) VALUES(?,?,?,?) ON CONFLICT(project,path) DO UPDATE SET hash=excluded.hash, ts=excluded.ts`, project, path, sha(b), now())
	return err
}

// ---------------------------------------------------------------- backups

// BackupBeforeWrite copies the current file into data/backups/<project>/<stamp>/<path>.
// Call it before any model-driven change. Returns the backup stamp ("" if the file is new).
func (m *Memory) BackupBeforeWrite(project, dir, path string) (string, error) {
	full, err := safeJoin(dir, path)
	if err != nil {
		return "", err
	}
	src, err := os.Open(full)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer src.Close()
	stamp := time.Now().UTC().Format("20060102T150405.000000000Z")
	dst := filepath.Join(m.Root, "data", "backups", project, stamp, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	out, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	defer out.Close()
	if _, err := io.Copy(out, src); err != nil {
		return "", err
	}
	return stamp, nil
}

func (m *Memory) RestoreBackup(project, dir, path, stamp string) error {
	full, err := safeJoin(dir, path)
	if err != nil {
		return err
	}
	if strings.ContainsAny(stamp, `/\`) || strings.Contains(stamp, "..") {
		return errors.New("stamp غير سليم")
	}
	b, err := readFileMaybePacked(filepath.Join(m.Root, "data", "backups", project, stamp, filepath.FromSlash(path)))
	if err != nil {
		return err
	}
	return os.WriteFile(full, b, 0o644)
}

// ---------------------------------------------------------------- git

func gitAvailable() bool { _, err := exec.LookPath("git"); return err == nil }

func git(dir string, args ...string) (string, error) {
	cmd := hiddenCommand("git", append([]string{"-c", "user.name=Company App", "-c", "user.email=app@local", "-c", "core.autocrlf=false"}, args...)...)
	cmd.Dir = dir
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// GitInit makes the project a git repo (once). Returns an Arabic error if git is missing.
func GitInit(dir string) error {
	if !gitAvailable() {
		return errors.New("git مش منصب على الجهاز")
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return nil
	}
	_, err := git(dir, "init", "-q")
	return err
}

// GitCommit commits everything; returns the short hash, or "" if nothing changed.
func GitCommit(dir, msg string) (string, error) {
	if _, err := git(dir, "add", "-A"); err != nil {
		return "", err
	}
	if out, _ := git(dir, "status", "--porcelain"); out == "" {
		return "", nil
	}
	if out, err := git(dir, "commit", "-q", "-m", msg); err != nil {
		return "", fmt.Errorf("%v: %s", err, out)
	}
	return git(dir, "rev-parse", "--short", "HEAD")
}

func GitLog(dir string, n int) ([]string, error) {
	out, err := git(dir, "log", fmt.Sprintf("-%d", n), "--pretty=%h %ad %s", "--date=iso-strict")
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

// GitRestore puts the working tree back to a commit (keeps history: a new commit records it).
func GitRestore(dir, rev string) error {
	if !regexp.MustCompile(`^[0-9a-f]{4,40}$`).MatchString(rev) {
		return errors.New("رقم الـ commit غير سليم")
	}
	if _, err := git(dir, "checkout", rev, "--", "."); err != nil {
		return err
	}
	_, err := GitCommit(dir, "restore to "+rev)
	return err
}

// ---------------------------------------------------------------- lessons

type Lesson struct {
	ID        int64  `json:"id"`
	Category  string `json:"category"`
	Cause     string `json:"cause"`
	Signature string `json:"signature"`
	Fix       string `json:"fix"`
	Rule      string `json:"rule"`
	Uses      int    `json:"uses"`
}

// AddLesson stores a general lesson. A lesson with the same signature is updated, not duplicated.
func (m *Memory) AddLesson(l Lesson) (int64, error) {
	if !m.ready() {
		return 0, errNoDB
	}

	if strings.TrimSpace(l.Cause) == "" {
		return 0, errors.New("السبب مطلوب")
	}
	if l.Signature != "" {
		var id int64
		if err := m.DB.QueryRow(`SELECT id FROM lessons WHERE signature=?`, l.Signature).Scan(&id); err == nil {
			_, err = m.DB.Exec(`UPDATE lessons SET category=?,cause=?,fix=?,rule=?,ts=? WHERE id=?`, l.Category, l.Cause, l.Fix, l.Rule, now(), id)
			return id, err
		}
	}
	r, err := m.DB.Exec(`INSERT INTO lessons(ts,category,cause,signature,fix,rule) VALUES(?,?,?,?,?,?)`, now(), l.Category, l.Cause, l.Signature, l.Fix, l.Rule)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

var wordRe = regexp.MustCompile(`[\p{L}\p{N}_]{3,}`)

func tokens(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range wordRe.FindAllString(strings.ToLower(s), -1) {
		out[w] = true
	}
	return out
}

// RelevantLessons returns up to k lessons whose words overlap the task text, best first.
// Only these are injected into a model request, so tokens are not spent on unrelated lessons.
func (m *Memory) RelevantLessons(task string, k int) ([]Lesson, error) {
	rows, err := m.DB.Query(`SELECT id,COALESCE(category,''),cause,COALESCE(signature,''),COALESCE(fix,''),COALESCE(rule,''),uses FROM lessons`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tt := tokens(task)
	type sc struct {
		l Lesson
		s float64
	}
	var all []sc
	for rows.Next() {
		var l Lesson
		if err := rows.Scan(&l.ID, &l.Category, &l.Cause, &l.Signature, &l.Fix, &l.Rule, &l.Uses); err != nil {
			return nil, err
		}
		lt := tokens(l.Category + " " + l.Cause + " " + l.Signature + " " + l.Fix + " " + l.Rule)
		hit := 0
		for w := range lt {
			if tt[w] {
				hit++
			}
		}
		if hit > 0 {
			all = append(all, sc{l, float64(hit) / float64(len(lt)+3) * (1 + 0.05*float64(l.Uses))})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].s > all[j].s })
	var out []Lesson
	for i := 0; i < len(all) && i < k; i++ {
		out = append(out, all[i].l)
		m.DB.Exec(`UPDATE lessons SET uses=uses+1 WHERE id=?`, all[i].l.ID)
	}
	return out, rows.Err()
}

// AppendItem adds one point at the end of the plan (used for edits requested while the project runs).
func (m *Memory) AppendItem(project, phase, text string) (int, error) {
	var n int
	if err := m.DB.QueryRow(`SELECT COALESCE(MAX(num),0) FROM plan_items WHERE project=?`, project).Scan(&n); err != nil {
		return 0, err
	}
	n++
	_, err := m.DB.Exec(`INSERT INTO plan_items(project,num,phase,step,text,text_hash,updated) VALUES(?,?,?,?,?,?,?)`, project, n, phase, "", text, sha([]byte(text)), now())
	return n, err
}

func (m *Memory) Lessons(limit int) ([]Lesson, error) {
	if !m.ready() {
		return nil, errNoDB
	}

	rows, err := m.DB.Query(`SELECT id,COALESCE(category,''),cause,COALESCE(signature,''),COALESCE(fix,''),COALESCE(rule,''),uses FROM lessons ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Lesson{}
	for rows.Next() {
		var l Lesson
		if err := rows.Scan(&l.ID, &l.Category, &l.Cause, &l.Signature, &l.Fix, &l.Rule, &l.Uses); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// planEmptyReason says which of the two cases it is instead of one message for both:
// an empty plan, or a plan whose points were all accepted already.
func planEmptyReason(m *Memory, project string) string {
	if m != nil {
		if all, err := m.Ledger(project); err == nil && len(all) > 0 {
			return "كل نقاط الخطة اتقبلت — ضيف نقاط جديدة أو ولّد خطة تانية"
		}
	}
	return "مفيش نقاط في الخطة لسه — ولّد الخطة الأول"
}

// mergeNonCodePlan folds a plan item that asks for no code (a decision, a README note)
// into the next item that does. A run cannot build an item whose acceptance criterion is
// "document this choice", and retrying it five times only wastes the day.
func mergeNonCodePlan(md string) string {
	lines := strings.Split(md, "\n")
	var carry []string
	lastCode := -1
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		b := bulletRe.FindStringSubmatch(line)
		if b == nil {
			out = append(out, line)
			continue
		}
		if isCodePlanItem(b[1]) {
			txt := b[1]
			if len(carry) > 0 {
				txt += " (ومعاها: " + strings.Join(carry, "؛ ") + ")"
				carry = nil
			}
			lastCode = len(out)
			out = append(out, strings.Replace(line, b[1], txt, 1))
			continue
		}
		carry = append(carry, b[1])
	}
	if len(carry) > 0 && lastCode >= 0 {
		out[lastCode] += " (ومعاها: " + strings.Join(carry, "؛ ") + ")"
	}
	return strings.Join(out, "\n")
}

// isCodePlanItem decides from the acceptance criterion whether an item asks for real code.
// An item with no criterion at all is treated as code work, because we cannot tell.
func isCodePlanItem(text string) bool {
	l := strings.ToLower(text)
	crit := l
	for _, k := range []string{"معيار القبول", "معايير القبول", "acceptance"} {
		if i := strings.Index(l, k); i >= 0 {
			crit = l[i:]
		}
	}
	for _, k := range []string{"كود", "اختبار", "دالة", "build", "test", ".go", ".py", ".js", "endpoint", "api", "صفحة"} {
		if strings.Contains(crit, k) {
			return true
		}
	}
	for _, k := range []string{"توثيق", "readme", "قرار", "تسمية", "اختيار"} {
		if strings.Contains(crit, k) {
			return false
		}
	}
	return true
}
