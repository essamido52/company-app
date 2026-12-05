package app

// 122: a hallucination detector for code answers. The app cannot prove a sentence
// true, and it will not pretend to. What it can do is take the concrete claims an
// answer makes about a project (a file path, a route, a symbol in backticks, an
// import) and look each one up in the project itself. A claim that appears nowhere
// in the tree is reported as such, with the claim quoted, so the owner sees which
// parts of the answer stand on nothing.

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	hallFileRe  = regexp.MustCompile(`(?:^|[\s(«"'` + "`" + `])((?:[\w.-]+/)*[\w.-]+\.(?:go|py|ts|tsx|js|jsx|html|css|json|yaml|yml|toml|sh|sql|md))\b`)
	hallRouteRe = regexp.MustCompile(`(?:^|[\s(«"'` + "`" + `])(/(?:api|preview|d|v1)/[\w./:-]*)`)
	hallSymRe   = regexp.MustCompile("`([A-Za-z_][A-Za-z0-9_]{2,})`")
	// a module path is written bare in an answer more often than inside quotes:
	// the boundary keeps it from matching the tail of a URL.
	hallImportRe = regexp.MustCompile("(?:^|[\\s(«\"'`])([a-z0-9][a-z0-9-]*\\.[a-z]{2,}/[A-Za-z0-9._/-]+)")
)

var hallGoModRe = regexp.MustCompile(`(?m)^\s*(?:require\s+)?([a-z0-9][a-z0-9._\-]*\.[a-z0-9.\-]+(?:/[A-Za-z0-9._\-]+)*)\s+v[0-9]`)

type hallClaim struct {
	Kind  string `json:"kind"` // file | route | symbol | import
	Value string `json:"value"`
	OK    bool   `json:"ok"`
	Note  string `json:"note,omitempty"`
}

// hallTree is what the detector reads once per answer: the project's own paths,
// its code text and its declared modules.
type hallTree struct {
	root    string
	files   map[string]bool
	text    string
	modules []string
}

func loadHallTree(root string) hallTree {
	t := hallTree{root: root, files: map[string]bool{}}
	if root == "" {
		return t
	}
	var buf strings.Builder
	n := 0
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		base := filepath.Base(p)
		if info.IsDir() {
			switch base {
			case ".git", "node_modules", "vendor", "__pycache__", "dist", "build":
				return filepath.SkipDir
			}
			return nil
		}
		t.files[rel] = true
		if n < 3000 && strings.HasSuffix(base, ".go") && info.Size() < 512<<10 {
			if b, rerr := os.ReadFile(p); rerr == nil {
				buf.Write(b)
				buf.WriteByte('\n')
				n++
			}
		}
		return nil
	})
	t.text = buf.String()
	if b, err := os.ReadFile(filepath.Join(root, "go.mod")); err == nil {
		// both shapes count: "require x v1.2.3" on one line, and the block form
		// with one module per line. A module without a dot in its first element
		// is the project itself, never a dependency.
		for _, m := range hallGoModRe.FindAllStringSubmatch(string(b), -1) {
			t.modules = append(t.modules, m[1])
		}
	}
	return t
}

func (t hallTree) hasFile(claim string) bool {
	claim = strings.TrimPrefix(filepath.ToSlash(claim), "./")
	if t.files[claim] {
		return true
	}
	// an answer often names just the file, not its folder: app/router.go vs router.go
	for p := range t.files {
		if strings.HasSuffix(p, "/"+claim) {
			return true
		}
	}
	return false
}

func (t hallTree) hasModule(m string) bool {
	for _, x := range t.modules {
		if x == m || strings.HasPrefix(m, x+"/") {
			return true
		}
	}
	return false
}

func (g *Gateway) scanClaims(text, root string) []hallClaim {
	t := loadHallTree(root)
	seen := map[string]bool{}
	var out []hallClaim
	add := func(kind, val string, ok bool, note string) {
		k := kind + "\x00" + val
		if seen[k] || len(out) >= 40 {
			return
		}
		seen[k] = true
		out = append(out, hallClaim{Kind: kind, Value: val, OK: ok, Note: note})
	}
	for _, m := range hallFileRe.FindAllStringSubmatch(text, -1) {
		val := m[1]
		if t.root == "" {
			continue
		}
		if t.hasFile(val) {
			add("file", val, true, "")
		} else {
			add("file", val, false, "الملف ده مش موجود في المشروع")
		}
	}
	manifest := ""
	if t.root != "" {
		if b, err := os.ReadFile(filepath.Join(t.root, "app", "routes_manifest.txt")); err == nil {
			manifest = string(b)
		} else if b, err := os.ReadFile(filepath.Join(t.root, "routes_manifest.txt")); err == nil {
			manifest = string(b)
		}
	}
	for _, m := range hallRouteRe.FindAllStringSubmatch(text, -1) {
		val := strings.TrimRight(m[1], ".,;:)")
		if manifest == "" {
			continue
		}
		if strings.Contains(manifest, val) {
			add("route", val, true, "")
		} else {
			add("route", val, false, "المسار ده مش مسجل في المشروع")
		}
	}
	for _, m := range hallSymRe.FindAllStringSubmatch(text, -1) {
		name := m[1]
		if t.root == "" || len(name) < 3 {
			continue
		}
		if strings.Contains(name, ".") || strings.Contains(name, "/") {
			continue // a file or a host name in backticks, not a symbol
		}
		if t.text == "" {
			continue
		}
		if regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\b`).MatchString(t.text) {
			add("symbol", name, true, "")
		} else {
			add("symbol", name, false, "الاسم ده مش موجود في كود المشروع")
		}
	}
	for _, m := range hallImportRe.FindAllStringSubmatch(text, -1) {
		val := strings.TrimRight(m[1], ".,;:)")
		if t.root == "" || strings.Contains(val, " ") {
			continue
		}
		if t.hasModule(val) {
			add("import", val, true, "")
		} else {
			add("import", val, false, "الحزمة دي مش في go.mod")
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].OK && !out[j].OK })
	return out
}

func (g *Gateway) handleHallucCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "method")
		return
	}
	var in struct {
		Text    string `json:"text"`
		Project string `json:"project"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	root := ""
	if in.Project != "" {
		if st, err := os.Stat(g.projectPath(in.Project)); err == nil && st.IsDir() {
			root = g.projectPath(in.Project)
		}
	}
	claims := g.scanClaims(in.Text, root)
	okN, bad := 0, 0
	for _, c := range claims {
		if c.OK {
			okN++
		} else {
			bad++
		}
	}
	note := "الفحص بيقارن اللي الرد بيقوله بالمشروع الفعلي: مسارات ملفات، مسارات API، أسماء في باك تيك، وحزم في go.mod. اللي مش موجود بيتقال، لكن الفحص مش بيحكم على صحة الكلام نفسه."
	if root == "" {
		note = "مفيش مشروع مفتوح، فالفحص محتاج مشروع عشان يقارن بيه. افتح مشروع الأول."
	}
	jsonOut(w, map[string]any{"ok": true, "claims": claims, "checked": len(claims), "found": okN, "missing": bad, "note": note})
}
