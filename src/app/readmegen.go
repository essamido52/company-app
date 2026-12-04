package app

// C26: write a README for a project from the files that are actually there. It
// only says what it can see: entry points, languages, tests, scripts.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type scRepoScan struct {
	Files   []string
	Exts    map[string]int
	Entry   []string
	Scripts map[string]string
	Module  string
}

var scSkipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "dist": true, "build": true,
	".venv": true, "__pycache__": true, ".next": true, "target": true, "bin": true,
}

// scScanProject walks the project (bounded depth) and collects the facts a
// README needs.
func scScanProject(dir string, maxDepth int) scRepoScan {
	scan := scRepoScan{Exts: map[string]int{}, Scripts: map[string]string{}}
	root := dir
	filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if info != nil && scLinkType(info.Mode()) { // never read through a symlink or junction
			return nil
		}
		if err != nil || info == nil {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		if rel == "." {
			return nil
		}
		depth := strings.Count(filepath.ToSlash(rel), "/")
		if info.IsDir() {
			if scSkipDirs[info.Name()] || depth >= maxDepth {
				return filepath.SkipDir
			}
			return nil
		}
		if depth > maxDepth {
			return nil
		}
		rel = filepath.ToSlash(rel)
		scan.Files = append(scan.Files, rel)
		if ext := strings.ToLower(filepath.Ext(rel)); ext != "" {
			scan.Exts[ext]++
		}
		switch filepath.Base(rel) {
		case "main.go", "index.js", "index.ts", "app.py", "main.py", "server.js", "main.rs":
			scan.Entry = append(scan.Entry, rel)
		case "go.mod":
			if b, err := os.ReadFile(path); err == nil {
				for _, ln := range strings.Split(string(b), "\n") {
					ln = strings.TrimSpace(ln)
					if strings.HasPrefix(ln, "module ") {
						scan.Module = strings.TrimSpace(strings.TrimPrefix(ln, "module "))
					}
				}
			}
		case "package.json":
			if b, err := os.ReadFile(path); err == nil {
				var pkg struct {
					Name    string            `json:"name"`
					Scripts map[string]string `json:"scripts"`
				}
				if json.Unmarshal(b, &pkg) == nil {
					for k, v := range pkg.Scripts {
						scan.Scripts[k] = v
					}
					if scan.Module == "" && pkg.Name != "" {
						scan.Module = pkg.Name
					}
				}
			}
		}
		return nil
	})
	sort.Strings(scan.Files)
	return scan
}

// scLanguageName turns an extension into the language name shown in the README.
func scLanguageName(ext string) string {
	switch ext {
	case ".go":
		return "Go"
	case ".js", ".mjs", ".cjs":
		return "JavaScript"
	case ".ts", ".tsx":
		return "TypeScript"
	case ".py":
		return "Python"
	case ".rs":
		return "Rust"
	case ".html":
		return "HTML"
	case ".css":
		return "CSS"
	case ".json":
		return "JSON"
	case ".md":
		return "Markdown"
	case ".sh":
		return "Shell"
	case ".java":
		return "Java"
	case ".cs":
		return "C#"
	default:
		return strings.TrimPrefix(ext, ".")
	}
}

// scGenReadme builds the markdown. It never claims a feature the files do not show.
func scGenReadme(project, dir string) (string, error) {
	scan := scScanProject(dir, 3)
	if len(scan.Files) == 0 {
		return "", fmt.Errorf("فولدر المشروع %s فاضي، مفيش ملفات أكتب عنها", project)
	}
	type langCount struct {
		name string
		n    int
	}
	var langs []langCount
	for ext, n := range scan.Exts {
		if ext == ".json" || ext == ".md" || ext == ".txt" {
			continue
		}
		langs = append(langs, langCount{scLanguageName(ext), n})
	}
	sort.Slice(langs, func(i, j int) bool { return langs[i].n > langs[j].n })
	name := project
	if scan.Module != "" {
		name = scan.Module
	}
	var sb strings.Builder
	sb.WriteString("# " + name + "\n\n")
	sb.WriteString("مشروع " + project + "، والمحتوى ده متولّد من الملفات الموجودة فعلا في الفولدر.\n\n")
	if len(langs) > 0 {
		var parts []string
		for i, l := range langs {
			if i >= 3 {
				break
			}
			parts = append(parts, l.name+" ("+scItoa(l.n)+" ملف)")
		}
		sb.WriteString("## التقنيات\n\n" + strings.Join(parts, ", ") + "\n\n")
	}
	if len(scan.Entry) > 0 {
		sb.WriteString("## نقط البداية\n\n")
		for _, e := range scan.Entry {
			sb.WriteString("- `" + e + "`\n")
		}
		sb.WriteString("\n")
	}
	sb.WriteString("## التشغيل\n\n")
	switch {
	case hasFile(dir, "go.mod"):
		sb.WriteString("```\ngo run .\n```\n\n")
	case hasFile(dir, "package.json"):
		start := "npm start"
		if v, ok := scan.Scripts["start"]; ok {
			start = "npm start  # " + v
		}
		sb.WriteString("```\nnpm install\n" + start + "\n```\n\n")
	case hasFile(dir, "requirements.txt"):
		sb.WriteString("```\npip install -r requirements.txt\npython main.py\n```\n\n")
	default:
		sb.WriteString("مفيش ملف تشغيل معروف في المشروع. شوف نقط البداية فوق.\n\n")
	}
	sb.WriteString("## الاختبارات\n\n")
	if v, ok := scan.Scripts["test"]; ok {
		sb.WriteString("```\nnpm test  # " + v + "\n```\n\n")
	} else if hasFile(dir, "go.mod") {
		sb.WriteString("```\ngo test ./...\n```\n\n")
	} else if hasFile(dir, "pytest.ini") {
		sb.WriteString("```\npytest\n```\n\n")
	} else {
		sb.WriteString("مفيش اختبارات ظاهرة في الملفات.\n\n")
	}
	sb.WriteString("## الهيكل\n\n```\n")
	for i, f := range scan.Files {
		if i >= 40 {
			sb.WriteString("...\n")
			break
		}
		sb.WriteString(f + "\n")
	}
	sb.WriteString("```\n")
	return sb.String(), nil
}

func (g *Gateway) handleReadmeGen(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		proj := r.URL.Query().Get("project")
		if proj == "" {
			jsonOut(w, map[string]any{"ok": true, "hint": "اختار مشروع في ?project= وهكتب الـ README من ملفاته."})
			return
		}
		dir, err := scProjectDir(g, proj)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		md, err := scGenReadme(proj, dir)
		if err != nil {
			jsonOut(w, map[string]any{"ok": false, "hint": err.Error()})
			return
		}
		jsonOut(w, map[string]any{"ok": true, "project": proj, "readme": md})
		return
	}
	var in struct {
		Project string `json:"project"`
		Write   bool   `json:"write"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	dir, err := scProjectDir(g, in.Project)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	md, err := scGenReadme(in.Project, dir)
	if err != nil {
		jsonOut(w, map[string]any{"ok": false, "hint": err.Error()})
		return
	}
	out := map[string]any{"ok": true, "project": in.Project, "readme": md}
	if in.Write {
		path := filepath.Join(dir, "README.md")
		if _, err := os.Stat(path); err == nil {
			out["hint"] = "فيه README موجود بالفعل، مش كتبت فوقه. شوف النص وانسخه لو عايزه."
			jsonOut(w, out)
			return
		}
		if err := os.WriteFile(path, []byte(md), 0o644); err != nil {
			writeErr(w, 400, "مقدرتش أكتب README")
			return
		}
		out["path"] = path
		out["message"] = "الـ README اتكتب من ملفات المشروع"
	}
	jsonOut(w, out)
}
