package app

// D6: dependency detector. Reads imports and SUGGESTS install commands as text.
// It never runs anything.

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type sdDep struct {
	Lang    string `json:"lang"`
	Name    string `json:"name"`
	Suggest string `json:"suggest"`
	Files   int    `json:"files"`
}

var (
	sdGoImpRe = regexp.MustCompile(`(?m)^\s*(?:import\s+)?(?:[A-Za-z_.]+\s+)?"([^"\s]+)"\s*$`)
	sdPyImpRe = regexp.MustCompile(`(?m)^\s*(?:import\s+([A-Za-z_][A-Za-z0-9_]*)|from\s+([A-Za-z_][A-Za-z0-9_]*)[\w.]*\s+import\s)`)
	sdJsImpRe = regexp.MustCompile(`(?:from\s+|require\(\s*|import\s+)['"]([^'"]+)['"]`)
)

var sdPyStd = map[string]bool{}
var sdNodeBuiltin = map[string]bool{}

func init() {
	for _, s := range strings.Fields(`abc argparse array ast asyncio base64 binascii bisect builtins calendar cmath collections concurrent configparser contextlib copy csv ctypes dataclasses datetime decimal difflib email enum errno fnmatch fractions functools gc getpass glob gzip hashlib heapq hmac html http importlib inspect io itertools json keyword locale logging math mimetypes multiprocessing numbers operator os pathlib pickle platform pprint queue random re secrets select shlex shutil signal smtplib socket sqlite3 ssl stat statistics string struct subprocess sys tempfile textwrap threading time timeit tkinter traceback types typing unicodedata unittest urllib uuid warnings weakref webbrowser xml zipfile zlib zoneinfo __future__`) {
		sdPyStd[s] = true
	}
	for _, s := range strings.Fields(`assert buffer child_process cluster crypto dgram dns events fs http http2 https net os path perf_hooks process querystring readline stream string_decoder timers tls url util v8 vm worker_threads zlib`) {
		sdNodeBuiltin[s] = true
	}
}

var sdPyPip = map[string]string{"cv2": "opencv-python", "PIL": "pillow", "yaml": "pyyaml", "sklearn": "scikit-learn", "bs4": "beautifulsoup4", "dotenv": "python-dotenv", "dateutil": "python-dateutil", "serial": "pyserial"}

func sdJsPkg(spec string) string {
	if strings.HasPrefix(spec, "@") {
		parts := strings.SplitN(spec, "/", 3)
		if len(parts) >= 2 {
			return parts[0] + "/" + parts[1]
		}
		return spec
	}
	return strings.SplitN(spec, "/", 2)[0]
}

// sdDetectDeps scans a project directory. Packages already declared in the
// project's manifest (go.mod, requirements.txt, package.json) are left out.
func sdDetectDeps(root string) []sdDep {
	found := map[string]*sdDep{}
	localPy := map[string]bool{}
	goMod, _ := os.ReadFile(filepath.Join(root, "go.mod"))
	modPath := ""
	if m := regexp.MustCompile(`(?m)^module\s+(\S+)`).FindStringSubmatch(string(goMod)); m != nil {
		modPath = m[1]
	}
	req, _ := os.ReadFile(filepath.Join(root, "requirements.txt"))
	pkgJSON, _ := os.ReadFile(filepath.Join(root, "package.json"))
	sdWalk(root, func(p, rel string, size int64) {
		if strings.HasSuffix(rel, ".py") {
			localPy[strings.TrimSuffix(filepath.Base(rel), ".py")] = true
		}
		if d := filepath.Dir(rel); d != "." && strings.HasSuffix(rel, "__init__.py") {
			localPy[filepath.Base(d)] = true
		}
	})
	add := func(lang, name, cmd string) {
		k := lang + ":" + name
		if d := found[k]; d != nil {
			d.Files++
			return
		}
		found[k] = &sdDep{lang, name, cmd, 1}
	}
	sdWalk(root, func(p, rel string, size int64) {
		ext := strings.ToLower(filepath.Ext(rel))
		if size > 1<<20 || (ext != ".go" && ext != ".py" && ext != ".js" && ext != ".ts" && ext != ".jsx" && ext != ".tsx" && ext != ".mjs") {
			return
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return
		}
		src := string(b)
		switch ext {
		case ".go":
			if strings.HasSuffix(rel, "_test.go") {
				// test imports still count
			}
			for _, m := range sdGoImpRe.FindAllStringSubmatch(src, -1) {
				path := m[1]
				first := strings.SplitN(path, "/", 2)[0]
				if !strings.Contains(first, ".") || (modPath != "" && strings.HasPrefix(path, modPath)) {
					continue
				}
				if strings.Contains(string(goMod), path) || strings.Contains(string(goMod), strings.Join(strings.SplitN(path, "/", 4)[:min(3, len(strings.SplitN(path, "/", 4)))], "/")) {
					continue
				}
				add("go", path, "go get "+path)
			}
		case ".py":
			for _, m := range sdPyImpRe.FindAllStringSubmatch(src, -1) {
				n := m[1] + m[2]
				if n == "" || sdPyStd[n] || localPy[n] {
					continue
				}
				pip := n
				if v, ok := sdPyPip[n]; ok {
					pip = v
				}
				if strings.Contains(strings.ToLower(string(req)), strings.ToLower(pip)) {
					continue
				}
				add("python", n, "pip install "+pip)
			}
		default:
			for _, m := range sdJsImpRe.FindAllStringSubmatch(src, -1) {
				spec := m[1]
				if strings.HasPrefix(spec, ".") || strings.HasPrefix(spec, "/") || strings.HasPrefix(spec, "node:") {
					continue
				}
				pkg := sdJsPkg(spec)
				if sdNodeBuiltin[pkg] || strings.Contains(string(pkgJSON), `"`+pkg+`"`) {
					continue
				}
				add("js", pkg, "npm install "+pkg)
			}
		}
	})
	var out []sdDep
	for _, d := range found {
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Lang != out[j].Lang {
			return out[i].Lang < out[j].Lang
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func (g *Gateway) registerDepSuggest(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/deps", func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("project")
		if name == "" {
			sdHint(w, "اختار مشروع الأول (project=)", map[string]any{"deps": []sdDep{}})
			return
		}
		dir, ok := g.sdProjectDir(w, name)
		if !ok {
			return
		}
		deps := sdDetectDeps(dir)
		jsonOut(w, map[string]any{"ok": true, "count": len(deps), "deps": deps, "note": "ده اقتراح بس. مفيش حاجة اتنفذت. نفّذ الأمر بنفسك بعد ما توافق."})
	})
}
