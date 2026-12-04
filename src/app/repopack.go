package app

// Stream G4: pack a whole project into one text file the model can read.
// repomix-inspired, native. It respects the project's .gitignore, skips binary
// and huge files, and runs the stream F secret scan so a key never leaves the
// machine inside a pack. Nothing is uploaded anywhere.

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	repoPackMaxFile   = 256 << 10
	repoPackMaxTotal  = 2 << 20
	repoPackMaxFiles  = 800
	repoPackMaxSecret = 20
)

type repoPackFile struct {
	Path   string `json:"path"`
	Bytes  int    `json:"bytes"`
	Reason string `json:"reason,omitempty"` // why it was skipped
}

type repoPackResult struct {
	Project  string         `json:"project"`
	Text     string         `json:"text"`
	Files    int            `json:"files"`
	Bytes    int            `json:"bytes"`
	Included []string       `json:"included"`
	Skipped  []repoPackFile `json:"skipped"`
	Secrets  int            `json:"secrets"`
	Note     string         `json:"note,omitempty"`
}

// repoPackIgnore parses a .gitignore into simple match rules (name, dir/ and
// *.ext forms). Full gitignore syntax is bigger than what a pack needs.
func repoPackIgnore(root string) []string {
	gi, cerr := confinePath(root, ".gitignore") // a .gitignore that is a link out of the project is not read
	if cerr != nil {
		return nil
	}
	b, err := os.ReadFile(gi)
	if err != nil {
		return nil
	}
	var rules []string
	for _, ln := range strings.Split(string(b), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" || strings.HasPrefix(ln, "#") || strings.HasPrefix(ln, "!") {
			continue
		}
		rules = append(rules, strings.TrimSuffix(strings.TrimPrefix(ln, "/"), "/"))
	}
	return rules
}

// repoPackIgnored reports whether a relative path matches one of the rules.
func repoPackIgnored(rel string, isDir bool, rules []string) bool {
	// filepath.Rel gives backslashes on Windows while .gitignore rules are written with
	// slashes, so "sub\private.txt" never matched "sub/private.txt". Compare in one form.
	rel = strings.ReplaceAll(filepath.ToSlash(rel), "\\", "/")
	base := filepath.Base(rel)
	for _, r := range rules {
		if r == "" {
			continue
		}
		if strings.Contains(r, "*") {
			if ok, _ := filepath.Match(r, base); ok {
				return true
			}
			if ok, _ := filepath.Match(r, rel); ok { // a rule with a folder in it, like docs/*.md
				return true
			}
			continue
		}
		// r == rel covers a rule that names a nested path (sub/private.txt): without it the
		// rule never matched its own file and the file went into the pack.
		if r == rel || r == base || strings.HasSuffix(rel, "/"+r) || strings.HasPrefix(rel, r+"/") {
			return true
		}
	}
	return false
}

var repoPackSkipDir = map[string]bool{".git": true, "node_modules": true, "vendor": true, ".venv": true,
	"venv": true, "__pycache__": true, "dist": true, "build": true, ".idea": true, ".vscode": true}

var repoPackSkipExt = map[string]bool{".exe": true, ".dll": true, ".so": true, ".dylib": true, ".zip": true,
	".gz": true, ".tar": true, ".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
	".ico": true, ".pdf": true, ".mp4": true, ".mp3": true, ".wav": true, ".woff": true, ".woff2": true,
	".ttf": true, ".otf": true, ".class": true, ".jar": true, ".bin": true, ".enc": true, ".key": true}

// repoPack builds the single-file pack for a project folder.
func repoPack(root, project string) repoPackResult {
	res := repoPackResult{Project: project, Included: []string{}, Skipped: []repoPackFile{}}
	rules := repoPackIgnore(root)
	// Reuse the stream F scan once for the whole folder instead of guessing per file.
	flagged := map[string]int{}
	if rep := SecretScanDir(root); rep.Total > 0 {
		for _, f := range rep.Files {
			flagged[f.File] = len(f.Hits)
		}
	}
	var b strings.Builder
	b.WriteString("# مشروع " + project + "\n\n")
	b.WriteString("الحزمة دي فيها ملفات المشروع كنص واحد. اتشالت الملفات الثنائية والكبيرة، وأي ملف فيه سر اتشال قبل ما يتكتب.\n\n")
	var tree []string
	filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if info != nil && scLinkType(info.Mode()) { // never read through a symlink or junction
			return nil
		}
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		if rel == "." {
			return nil
		}
		// one form everywhere: .gitignore rules are written with slashes, and the pack
		// headers are read by a person on any OS. filepath.Rel gives backslashes on Windows,
		// which made every nested rule miss and leaked the ignored file into the pack.
		rel = strings.ReplaceAll(filepath.ToSlash(rel), "\\", "/")
		if info.IsDir() {
			if repoPackSkipDir[info.Name()] || repoPackIgnored(rel, true, rules) {
				res.Skipped = append(res.Skipped, repoPackFile{Path: rel, Reason: "مجلد متجاهل"})
				return filepath.SkipDir
			}
			return nil
		}
		if repoPackIgnored(rel, false, rules) {
			res.Skipped = append(res.Skipped, repoPackFile{Path: rel, Reason: "متجاهل في .gitignore"})
			return nil
		}
		if repoPackSkipExt[strings.ToLower(filepath.Ext(rel))] {
			res.Skipped = append(res.Skipped, repoPackFile{Path: rel, Reason: "ملف ثنائي"})
			return nil
		}
		if info.Size() > repoPackMaxFile {
			res.Skipped = append(res.Skipped, repoPackFile{Path: rel, Bytes: int(info.Size()), Reason: "أكبر من 256 كيلو"})
			return nil
		}
		if res.Files >= repoPackMaxFiles {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			res.Skipped = append(res.Skipped, repoPackFile{Path: rel, Reason: "مقدرناش نقراه"})
			return nil
		}
		text := string(body)
		if !isMostlyText(text) {
			res.Skipped = append(res.Skipped, repoPackFile{Path: rel, Reason: "مش نص"})
			return nil
		}
		if n := flagged[filepath.ToSlash(rel)]; n > 0 {
			res.Secrets += n
			res.Skipped = append(res.Skipped, repoPackFile{Path: rel, Reason: "فيه " + strconv.Itoa(n) + " سر ظاهر، اتشال من الحزمة"})
			return nil
		}
		if b.Len()+len(text) > repoPackMaxTotal {
			res.Skipped = append(res.Skipped, repoPackFile{Path: rel, Reason: "الحزمة وصلت الحد الأقصى 2 ميجا"})
			return nil
		}
		tree = append(tree, rel)
		b.WriteString("## " + rel + "\n```" + repoPackLang(rel) + "\n")
		b.WriteString(text)
		if !strings.HasSuffix(text, "\n") {
			b.WriteString("\n")
		}
		b.WriteString("```\n\n")
		res.Files++
		return nil
	})
	sort.Strings(tree)
	res.Included = tree
	if res.Files == 0 {
		res.Note = "مفيش ملفات نصية اتضافت. اتأكد إن المشروع فيه كود وإن .gitignore مش شايل كل حاجة."
	}
	res.Text = b.String()
	res.Bytes = len(res.Text)
	return res
}

// isMostlyText rejects binary payloads that slipped past the extension check.
func isMostlyText(s string) bool {
	if s == "" {
		return true
	}
	s = utf8clip(s, 4096)
	bad := 0
	for _, r := range s {
		if r == 0 {
			return false
		}
		if r < 32 && r != '\n' && r != '\r' && r != '\t' {
			bad++
		}
	}
	return bad*20 < len(s)
}

func repoPackLang(rel string) string {
	switch strings.ToLower(filepath.Ext(rel)) {
	case ".go":
		return "go"
	case ".py":
		return "python"
	case ".js":
		return "javascript"
	case ".ts":
		return "typescript"
	case ".json":
		return "json"
	case ".md":
		return "markdown"
	case ".sql":
		return "sql"
	case ".sh":
		return "bash"
	case ".yaml", ".yml":
		return "yaml"
	}
	return "text"
}

func (g *Gateway) registerRepoPack(mux *http.ServeMux) {
	g.regAPI(mux, "/api/repopack", func(w http.ResponseWriter, r *http.Request) {
		proj, dir, ok := g.fProject(w, r)
		if !ok {
			return
		}
		res := repoPack(dir, proj)
		if r.URL.Query().Get("save") == "1" {
			outDir := filepath.Join(g.P.Data(), "repopack")
			os.MkdirAll(outDir, 0o755)
			name := proj + "-" + time.Now().UTC().Format("20060102-150405") + ".md"
			if err := os.WriteFile(filepath.Join(outDir, name), []byte(res.Text), 0o644); err == nil {
				jsonOut(w, map[string]any{"ok": true, "saved": filepath.Join(outDir, name), "files": res.Files, "bytes": res.Bytes, "secrets": res.Secrets})
				return
			}
		}
		jsonOut(w, map[string]any{"ok": true, "pack": res, "local_only": true})
	})
}
