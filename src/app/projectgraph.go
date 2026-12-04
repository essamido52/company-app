package app

// Stream E2: project graph (inspired by LightRAG, native, no model). Entities
// are the project symbols (files, functions, types). Relations are who calls
// whom (and which file defines what). Search starts from an entity and returns
// the related files. Go is parsed with go/parser; py/js/ts use simple patterns.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type PGEntity struct {
	Name string `json:"name"`
	Kind string `json:"kind"` // file func type
	File string `json:"file"`
}

type ProjectGraph struct {
	Entities map[string]PGEntity `json:"entities"` // key kind:file:name
	Calls    map[string][]string `json:"-"`        // caller key -> callee keys
	byName   map[string][]string // symbol name -> keys
}

var (
	pgPyDef = regexp.MustCompile(`^\s*(?:async\s+)?def\s+([A-Za-z_]\w*)|^\s*class\s+([A-Za-z_]\w*)`)
	pgJsDef = regexp.MustCompile(`^\s*(?:export\s+)?(?:async\s+)?function\s+([A-Za-z_$][\w$]*)|^\s*(?:export\s+)?class\s+([A-Za-z_$][\w$]*)`)
	pgIdent = regexp.MustCompile(`[A-Za-z_$][\w$]*\s*\(`)
)

func (pg *ProjectGraph) add(kind, file, name string) string {
	k := kind + ":" + file + ":" + name
	pg.Entities[k] = PGEntity{Name: name, Kind: kind, File: file}
	if kind != "file" {
		pg.byName[name] = append(pg.byName[name], k)
	}
	return k
}

// buildProjectGraph scans root (skips .git, node_modules, vendor, hidden dirs).
func buildProjectGraph(root string) (*ProjectGraph, error) {
	pg := &ProjectGraph{Entities: map[string]PGEntity{}, Calls: map[string][]string{}, byName: map[string][]string{}}
	type pending struct {
		caller string
		callee string
	}
	var pend []pending
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if d != nil && scLinkType(d.Type()) { // never read through a symlink or junction
			return nil
		}
		if err != nil {
			return nil
		}
		n := d.Name()
		if d.IsDir() {
			if p != root && (strings.HasPrefix(n, ".") || n == "node_modules" || n == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(n))
		if ext != ".go" && ext != ".py" && ext != ".js" && ext != ".ts" {
			return nil
		}
		if fi, e := d.Info(); e != nil || fi.Size() > 2<<20 {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		fk := pg.add("file", rel, rel)
		src, e := os.ReadFile(p)
		if e != nil {
			return nil
		}
		if ext == ".go" {
			fset := token.NewFileSet()
			f, e := parser.ParseFile(fset, p, src, 0)
			if f == nil {
				return nil
			}
			_ = e // partial ASTs are still useful
			for _, decl := range f.Decls {
				switch d := decl.(type) {
				case *ast.GenDecl:
					for _, sp := range d.Specs {
						if ts, ok := sp.(*ast.TypeSpec); ok {
							pg.Calls[fk] = append(pg.Calls[fk], pg.add("type", rel, ts.Name.Name))
						}
					}
				case *ast.FuncDecl:
					k := pg.add("func", rel, d.Name.Name)
					pg.Calls[fk] = append(pg.Calls[fk], k)
					if d.Body == nil {
						continue
					}
					ast.Inspect(d.Body, func(n ast.Node) bool {
						if c, ok := n.(*ast.CallExpr); ok {
							switch fn := c.Fun.(type) {
							case *ast.Ident:
								pend = append(pend, pending{k, fn.Name})
							case *ast.SelectorExpr:
								pend = append(pend, pending{k, fn.Sel.Name})
							}
						}
						return true
					})
				}
			}
			return nil
		}
		re := pgJsDef
		if ext == ".py" {
			re = pgPyDef
		}
		cur := fk
		for _, line := range strings.Split(string(src), "\n") {
			if m := re.FindStringSubmatch(line); m != nil {
				name, kind := m[1], "func"
				if name == "" {
					name, kind = m[2], "type"
				}
				k := pg.add(kind, rel, name)
				pg.Calls[fk] = append(pg.Calls[fk], k)
				cur = k
				continue
			}
			for _, id := range pgIdent.FindAllString(line, -1) {
				pend = append(pend, pending{cur, strings.TrimSpace(strings.TrimSuffix(id, "("))})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, p := range pend {
		for _, k := range pg.byName[p.callee] {
			if k != p.caller && pg.Entities[k].Kind == "func" {
				pg.Calls[p.caller] = append(pg.Calls[p.caller], k)
			}
		}
	}
	return pg, nil
}

// PGResult is what a search returns.
type PGResult struct {
	Start    []PGEntity `json:"start"`
	Related  []PGEntity `json:"related"`
	Files    []string   `json:"files"`
	Entities int        `json:"entities_total"`
}

// Search starts from every entity named name (or a file path) and walks the
// call relations both ways up to depth. It returns the related files, nearest first.
func (pg *ProjectGraph) Search(name string, depth int) PGResult {
	if depth < 1 {
		depth = 1
	}
	if depth > 4 {
		depth = 4
	}
	res := PGResult{Start: []PGEntity{}, Related: []PGEntity{}, Files: []string{}, Entities: len(pg.Entities)}
	rev := map[string][]string{}
	for a, bs := range pg.Calls {
		for _, b := range bs {
			rev[b] = append(rev[b], a)
		}
	}
	dist := map[string]int{}
	var queue []string
	for k, e := range pg.Entities {
		if e.Name == name {
			dist[k] = 0
			queue = append(queue, k)
			res.Start = append(res.Start, e)
		}
	}
	sort.Slice(res.Start, func(i, j int) bool { return res.Start[i].File+res.Start[i].Name < res.Start[j].File+res.Start[j].Name })
	for len(queue) > 0 {
		k := queue[0]
		queue = queue[1:]
		if dist[k] >= depth {
			continue
		}
		for _, nb := range append(append([]string{}, pg.Calls[k]...), rev[k]...) {
			if _, seen := dist[nb]; !seen {
				dist[nb] = dist[k] + 1
				queue = append(queue, nb)
			}
		}
	}
	fileDist := map[string]int{}
	var keys []string
	for k := range dist {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if dist[keys[i]] != dist[keys[j]] {
			return dist[keys[i]] < dist[keys[j]]
		}
		return keys[i] < keys[j]
	})
	for _, k := range keys {
		e := pg.Entities[k]
		if dist[k] > 0 && e.Kind != "file" {
			res.Related = append(res.Related, e)
		}
		if d, ok := fileDist[e.File]; !ok || dist[k] < d {
			fileDist[e.File] = dist[k]
		}
	}
	for f := range fileDist {
		res.Files = append(res.Files, f)
	}
	sort.Slice(res.Files, func(i, j int) bool {
		if fileDist[res.Files[i]] != fileDist[res.Files[j]] {
			return fileDist[res.Files[i]] < fileDist[res.Files[j]]
		}
		return res.Files[i] < res.Files[j]
	})
	return res
}

func (g *Gateway) registerProjectGraph(mux *http.ServeMux) {
	g.regAPI(mux, "/api/graph", func(w http.ResponseWriter, r *http.Request) {
		proj := r.URL.Query().Get("project")
		q := r.URL.Query().Get("q")
		if proj == "" || strings.ContainsAny(proj, `/\`) || strings.Contains(proj, "..") {
			streamEJSON(w, 400, map[string]any{"error": "اكتب اسم مشروع صح في project"})
			return
		}
		dir := filepath.Join(g.P.Root, "projects", proj)
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			streamEJSON(w, 404, map[string]any{"error": "المشروع مش موجود", "project": proj})
			return
		}
		pg, err := buildProjectGraph(dir)
		if err != nil {
			streamEJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		if q == "" {
			streamEJSON(w, 200, map[string]any{"entities_total": len(pg.Entities), "hint": "ابعت q=اسم دالة أو نوع عشان تشوف الملفات المرتبطة"})
			return
		}
		d, _ := strconv.Atoi(r.URL.Query().Get("depth"))
		res := pg.Search(q, d)
		if len(res.Start) == 0 {
			streamEJSON(w, 200, map[string]any{"result": res, "hint": "مفيش كيان بالاسم ده في المشروع"})
			return
		}
		streamEJSON(w, 200, map[string]any{"result": res})
	})
}
