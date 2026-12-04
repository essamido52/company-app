package app

// Stream F3: structural search and replace. Inspired by ast-grep.
// Go: real go/ast matching. A pattern is Go code where $NAME matches any single
// expression and $$$NAME matches any list (call args, etc). Replacement
// templates reuse the same $NAME. Python: simple line patterns with the same
// metavariables. If ast-grep is installed it can be used with engine=astgrep.

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"
)

type StructMatch struct {
	File    string            `json:"file"`
	Line    int               `json:"line"`
	Text    string            `json:"text"`
	Binds   map[string]string `json:"binds,omitempty"`
	Replace string            `json:"replace,omitempty"`
}

type StructReport struct {
	Project string        `json:"project,omitempty"`
	Lang    string        `json:"lang"`
	Engine  string        `json:"engine"`
	Matches []StructMatch `json:"matches"`
	Applied int           `json:"applied"`
	Files   []string      `json:"changed_files"`
	Notes   []string      `json:"notes"`
}

var stMV = regexp.MustCompile(`\$\$\$([A-Z_][A-Z0-9_]*)|\$([A-Z_][A-Z0-9_]*)`)

const stVar = "__mv_"
const stVarL = "__mvl_"

func stPatternToGo(p string) string {
	return stMV.ReplaceAllStringFunc(p, func(m string) string {
		if strings.HasPrefix(m, "$$$") {
			return stVarL + m[3:]
		}
		return stVar + m[1:]
	})
}

// stParsePattern parses the pattern as an expression, or as a statement when it is not one.
func stParsePattern(p string) (ast.Node, error) {
	src := stPatternToGo(p)
	if e, err := parser.ParseExpr(src); err == nil {
		return e, nil
	}
	f, err := parser.ParseFile(token.NewFileSet(), "p.go", "package p\nfunc _(){\n"+src+"\n}", 0)
	if err != nil {
		return nil, err
	}
	b := f.Decls[0].(*ast.FuncDecl).Body
	if len(b.List) != 1 {
		return nil, os.ErrInvalid
	}
	if es, ok := b.List[0].(*ast.ExprStmt); ok {
		return es.X, nil
	}
	return b.List[0], nil
}

type stBind map[string]ast.Node

var stNodeT = reflect.TypeOf((*ast.Node)(nil)).Elem()

func stMatch(p, n reflect.Value, b stBind, src []byte, fset *token.FileSet) bool {
	if !p.IsValid() || !n.IsValid() {
		return p.IsValid() == n.IsValid()
	}
	if p.Type() != n.Type() {
		return false
	}
	switch p.Kind() {
	case reflect.Interface, reflect.Ptr:
		if p.IsNil() || n.IsNil() {
			return p.IsNil() == n.IsNil()
		}
		if id, ok := p.Interface().(*ast.Ident); ok {
			if strings.HasPrefix(id.Name, stVar) {
				nn, ok := n.Interface().(ast.Node)
				if !ok {
					return false
				}
				if old, seen := b[id.Name]; seen {
					return stText(old, src, fset) == stText(nn, src, fset)
				}
				b[id.Name] = nn
				return true
			}
		}
		if p.Kind() == reflect.Ptr && (p.Type() == reflect.TypeOf((*ast.Object)(nil)) || p.Type() == reflect.TypeOf((*ast.Scope)(nil))) {
			return true
		}
		return stMatch(p.Elem(), n.Elem(), b, src, fset)
	case reflect.Struct:
		for i := 0; i < p.NumField(); i++ {
			if p.Type().Field(i).Type == reflect.TypeOf(token.Pos(0)) {
				continue
			}
			if !stMatch(p.Field(i), n.Field(i), b, src, fset) {
				return false
			}
		}
		return true
	case reflect.Slice:
		if p.Len() == 1 && p.Type().Elem().Implements(stNodeT) {
			if id, ok := p.Index(0).Interface().(*ast.Ident); ok && strings.HasPrefix(id.Name, stVarL) {
				return true
			}
		}
		if p.Len() != n.Len() {
			return false
		}
		for i := 0; i < p.Len(); i++ {
			if !stMatch(p.Index(i), n.Index(i), b, src, fset) {
				return false
			}
		}
		return true
	case reflect.String:
		return p.String() == n.String()
	case reflect.Int, reflect.Int64:
		return p.Int() == n.Int()
	case reflect.Bool:
		return p.Bool() == n.Bool()
	}
	return true
}

func stText(n ast.Node, src []byte, fset *token.FileSet) string {
	s, e := fset.Position(n.Pos()).Offset, fset.Position(n.End()).Offset
	if s < 0 || e > len(src) || s > e {
		return ""
	}
	return string(src[s:e])
}

// stListBinds fills $$$X for slice matches by re-matching call args.
func stListBinds(p, n ast.Node, b map[string]string, src []byte, fset *token.FileSet) {
	pc, ok1 := p.(*ast.CallExpr)
	nc, ok2 := n.(*ast.CallExpr)
	if !ok1 || !ok2 || len(pc.Args) != 1 {
		return
	}
	if id, ok := pc.Args[0].(*ast.Ident); ok && strings.HasPrefix(id.Name, stVarL) && len(nc.Args) > 0 {
		b[id.Name[len(stVarL):]] = string(src[fset.Position(nc.Args[0].Pos()).Offset:fset.Position(nc.Args[len(nc.Args)-1].End()).Offset])
	}
}

type stEdit struct {
	s, e int
	text string
	m    StructMatch
}

// StructGoFile finds (and optionally rewrites) matches in one Go source.
func StructGoFile(rel string, src []byte, pat ast.Node, repl string, hasRepl bool) ([]StructMatch, []byte, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, rel, src, parser.ParseComments)
	if err != nil {
		return nil, src, err
	}
	var edits []stEdit
	pv := reflect.ValueOf(pat)
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil || reflect.TypeOf(n) != reflect.TypeOf(pat) {
			return true
		}
		b := stBind{}
		if !stMatch(pv, reflect.ValueOf(n), b, src, fset) {
			return true
		}
		binds := map[string]string{}
		for k, v := range b {
			binds[strings.TrimPrefix(k, stVar)] = stText(v, src, fset)
		}
		stListBinds(pat, n, binds, src, fset)
		s, e := fset.Position(n.Pos()).Offset, fset.Position(n.End()).Offset
		m := StructMatch{File: rel, Line: fset.Position(n.Pos()).Line, Text: string(src[s:e]), Binds: binds}
		if len(m.Text) > 200 {
			m.Text = m.Text[:200] + "..."
		}
		if hasRepl {
			out := stMV.ReplaceAllStringFunc(repl, func(x string) string {
				return binds[strings.TrimLeft(x, "$")]
			})
			m.Replace = out
			edits = append(edits, stEdit{s, e, out, m})
		}
		edits = append(edits, stEdit{s: -1, m: m})
		return false
	})
	var ms []StructMatch
	var real []stEdit
	for _, e := range edits {
		if e.s == -1 {
			if !hasRepl {
				ms = append(ms, e.m)
			}
			continue
		}
		ms = append(ms, e.m)
		real = append(real, e)
	}
	if !hasRepl || len(real) == 0 {
		return ms, src, nil
	}
	sort.Slice(real, func(i, j int) bool { return real[i].s > real[j].s })
	out := append([]byte{}, src...)
	for _, e := range real {
		out = append(out[:e.s], append([]byte(e.text), out[e.e:]...)...)
	}
	if fm, err := format.Source(out); err == nil {
		out = fm
	} else {
		return ms, src, err
	}
	return ms, out, nil
}

// ---- Python (simple structural patterns) ----

func stPyRegex(p string) (*regexp.Regexp, []string) {
	var names []string
	var sb strings.Builder
	last := 0
	for _, loc := range stMV.FindAllStringSubmatchIndex(p, -1) {
		sb.WriteString(stPyLit(p[last:loc[0]]))
		if loc[2] >= 0 {
			names = append(names, p[loc[2]:loc[3]])
			sb.WriteString(`(.*)`)
		} else {
			names = append(names, p[loc[4]:loc[5]])
			sb.WriteString(`([^,()\s]+(?:\([^()]*\))?|"[^"]*"|'[^']*')`)
		}
		last = loc[1]
	}
	sb.WriteString(stPyLit(p[last:]))
	return regexp.MustCompile(sb.String()), names
}

func stPyLit(s string) string {
	parts := strings.Fields(s)
	_ = parts
	var sb strings.Builder
	prevSpace := false
	for _, r := range s {
		if r == ' ' || r == '\t' {
			if !prevSpace {
				sb.WriteString(`\s*`)
			}
			prevSpace = true
			continue
		}
		prevSpace = false
		sb.WriteString(regexp.QuoteMeta(string(r)))
	}
	return sb.String()
}

func StructPyFile(rel string, lines []string, pat, repl string, hasRepl bool) ([]StructMatch, []string) {
	re, names := stPyRegex(pat)
	var ms []StructMatch
	out := append([]string{}, lines...)
	for i, ln := range lines {
		if t := strings.TrimSpace(ln); strings.HasPrefix(t, "#") {
			continue
		}
		loc := re.FindStringSubmatchIndex(ln)
		if loc == nil {
			continue
		}
		binds := map[string]string{}
		for k, n := range names {
			binds[n] = ln[loc[2+2*k]:loc[3+2*k]]
		}
		m := StructMatch{File: rel, Line: i + 1, Text: strings.TrimSpace(ln), Binds: binds}
		if hasRepl {
			r := stMV.ReplaceAllStringFunc(repl, func(x string) string { return binds[strings.TrimLeft(x, "$")] })
			m.Replace = r
			out[i] = ln[:loc[0]] + r + ln[loc[1]:]
		}
		ms = append(ms, m)
	}
	return ms, out
}

const astGrepMinVersion = "0.50.0"

var semverRe = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)`)

// astGrepSafe reports whether the installed ast-grep may run on a project we did not write.
// Before 0.50.0 ast-grep had a code execution bug (GHSA-cmvf-x8f7-rvp6), and it reads the
// project's own sgconfig.yml, so an old binary on an untrusted project runs that project's
// code. An unknown version is treated as unsafe: we fall back to the native engine.
func astGrepSafe(dir string) (bool, string) {
	// Run the probe OUTSIDE the project: ast-grep reads sgconfig.yml from its working
	// directory, so asking an old binary for its version inside the project would already
	// execute the project's rules before we could decide not to use it.
	probeDir, perr := os.MkdirTemp("", "astgrep-probe")
	if perr != nil {
		return false, "مقدرتش أجهز مكان آمن للفحص"
	}
	defer os.RemoveAll(probeDir)
	out, err, ok := run(probeDir, 20*time.Second, "ast-grep", "--version")
	if !ok {
		return false, "مش منصب"
	}
	ver := strings.TrimSpace(firstLines(out, 1))
	if err != nil {
		return false, ver
	}
	m := semverRe.FindStringSubmatch(out)
	if m == nil {
		return false, ver
	}
	major, minor := atoiDigits(m[1]), atoiDigits(m[2])
	if major > 0 || (major == 0 && minor >= 50) {
		return true, ver
	}
	return false, ver
}

// StructRun runs a search (and optional apply) over a project dir.
func StructRun(dir, lang, pattern, repl string, hasRepl, apply bool, engine string) (StructReport, error) {
	rep := StructReport{Lang: lang, Engine: "native", Matches: []StructMatch{}, Files: []string{}, Notes: []string{}}
	if engine == "astgrep" {
		if ok, ver := astGrepSafe(dir); !ok {
			rep.Notes = append(rep.Notes, "ast-grep ("+ver+") أقدم من "+astGrepMinVersion+" أو نسخته مش معروفة، وفيه ثغرة تنفيذ كود GHSA-cmvf-x8f7-rvp6 قبل 0.50.0، ومابنشغّلوش على مشروع فيه sgconfig.yml. اشتغلنا بالمحرك native.")
		} else {
			args := []string{"run", "-p", pattern, "-l", lang, "--json=compact"}
			if hasRepl {
				args = append(args, "-r", repl)
				if apply {
					args = append(args, "-U")
				}
			}
			out, _, ok := run(dir, time.Minute, "ast-grep", append(args, ".")...)
			if !ok {
				rep.Notes = append(rep.Notes, "ast-grep مش منصب، اشتغلنا بالمحرك native.")
			} else {
				var res []struct {
					File  string `json:"file"`
					Text  string `json:"text"`
					Range struct {
						Start struct {
							Line int `json:"line"`
						} `json:"start"`
					} `json:"range"`
				}
				if json.Unmarshal([]byte(out), &res) == nil {
					rep.Engine = "ast-grep"
					for _, r := range res {
						rep.Matches = append(rep.Matches, StructMatch{File: r.File, Line: r.Range.Start.Line + 1, Text: r.Text})
					}
					return rep, nil
				}
				rep.Notes = append(rep.Notes, "ast-grep رجّع ناتج مش مقروء، اشتغلنا native.")
			}
		}
	}
	switch lang {
	case "go":
		pn, err := stParsePattern(pattern)
		if err != nil {
			return rep, err
		}
		for _, p := range fWalk(dir, map[string]bool{".go": true}, 2<<20) {
			src, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			rel := fRel(dir, p)
			ms, out, err := StructGoFile(rel, src, pn, repl, hasRepl)
			if err != nil {
				rep.Notes = append(rep.Notes, rel+": "+err.Error())
				continue
			}
			rep.Matches = append(rep.Matches, ms...)
			if apply && hasRepl && !bytes.Equal(out, src) {
				if os.WriteFile(p, out, 0o644) == nil {
					rep.Applied += len(ms)
					rep.Files = append(rep.Files, rel)
				}
			}
		}
	case "python", "py":
		rep.Lang = "python"
		for _, p := range fWalk(dir, map[string]bool{".py": true}, 2<<20) {
			lines := patReadLines(p)
			rel := fRel(dir, p)
			ms, out := StructPyFile(rel, lines, pattern, repl, hasRepl)
			rep.Matches = append(rep.Matches, ms...)
			if apply && hasRepl && len(ms) > 0 {
				// a CRLF file must stay CRLF: rewriting it with LF turned a one-line edit
				// into a whole-file change on Windows
				nl := "\n"
				if b, err := os.ReadFile(p); err == nil && strings.Contains(string(b), "\r\n") {
					nl = "\r\n"
				}
				if os.WriteFile(p, []byte(strings.Join(out, nl)+nl), 0o644) == nil {
					rep.Applied += len(ms)
					rep.Files = append(rep.Files, rel)
				}
			}
		}
	default:
		rep.Notes = append(rep.Notes, "اللغات المدعومة: go و python.")
	}
	return rep, nil
}

func (g *Gateway) registerStructural(mux *http.ServeMux) {
	mux.HandleFunc("/api/structural", func(w http.ResponseWriter, r *http.Request) {
		p, dir, ok := g.fProject(w, r)
		if !ok {
			return
		}
		q := r.URL.Query()
		pattern := strings.TrimSpace(q.Get("pattern"))
		if pattern == "" {
			jsonOut(w, map[string]any{"ok": false, "hint": "اكتب pattern للبحث، مثال: fmt.Println($$$ARGS) . $X بتطابق تعبير واحد و $$$X بتطابق قائمة."})
			return
		}
		lang := strings.ToLower(q.Get("lang"))
		if lang == "" {
			lang = "go"
		}
		_, hasRepl := q["replace"]
		apply := q.Get("apply") == "1" && r.Method == "POST"
		rep, err := StructRun(dir, lang, pattern, q.Get("replace"), hasRepl, apply, q.Get("engine"))
		if err != nil {
			jsonOut(w, map[string]any{"ok": false, "hint": "الـ pattern مش مفهوم كـ " + lang + ": " + err.Error()})
			return
		}
		rep.Project = p
		msg := "لقينا " + itoa(len(rep.Matches)) + " تطابق."
		if hasRepl && !apply {
			msg += " ده معاينة بس، ابعت POST مع apply=1 عشان التعديل ينفذ."
		}
		if apply {
			msg = "اتعدّل " + itoa(rep.Applied) + " مكان في " + itoa(len(rep.Files)) + " ملف."
		}
		jsonOut(w, map[string]any{"ok": true, "report": rep, "summary": msg})
	})
}
