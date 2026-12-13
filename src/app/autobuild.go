package app

// 100: the auto build step, carried over from the old program. After a run finishes
// writing a project, the app builds it by itself and records the result, so the
// owner does not have to press a button to learn the project still compiles. It is
// a local compiler call: no model, no key, no request. Go projects get `go build
// ./...`, Python projects get a compile pass, and anything else says plainly that
// there is nothing to build instead of pretending it checked.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type autoBuildOut struct {
	Project string `json:"project"`
	OK      bool   `json:"ok"`
	Kind    string `json:"kind,omitempty"`
	Cmd     string `json:"cmd,omitempty"`
	Output  string `json:"output,omitempty"`
	Ms      int64  `json:"ms"`
	At      string `json:"at,omitempty"`
	Note    string `json:"note,omitempty"`
}

var buildMu sync.Mutex
var lastBuild = map[string]autoBuildOut{}

func buildKind(root string) (kind string, args []string) {
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
		return "go", []string{"go", "build", "./..."}
	}
	// 195: Node كمان، مش Go وPython بس. سكربت build لو موجود، وإلا tsc لو tsconfig.
	if pkg := filepath.Join(root, "package.json"); hasFile(root, "package.json") {
		var p struct {
			Scripts map[string]string `json:"scripts"`
		}
		if b, err := os.ReadFile(pkg); err == nil && json.Unmarshal(b, &p) == nil {
			if strings.TrimSpace(p.Scripts["build"]) != "" {
				return "node", []string{npmBin(), "run", "build"}
			}
		}
		if hasFile(root, "tsconfig.json") {
			return "node", []string{"npx", "--no-install", "tsc", "--noEmit"}
		}
		return "node-none", nil
	}
	if _, err := os.Stat(filepath.Join(root, "requirements.txt")); err == nil {
		return "python", []string{"python3", "-m", "compileall", "-q", "."}
	}
	has := false
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || has {
			return nil
		}
		if !info.IsDir() && strings.HasSuffix(p, ".py") {
			has = true
		}
		return nil
	})
	if has {
		return "python", []string{"python3", "-m", "compileall", "-q", "."}
	}
	return "", nil
}

// buildOnly compiles the project in place and returns the compiler's own words.
func buildOnly(root string) autoBuildOut {
	out := autoBuildOut{At: time.Now().Format(time.RFC3339)}
	root = buildRoot(root) // 179: المشروع ممكن يكون في مجلد فرعي
	kind, argv := buildKind(root)
	if kind == "node-none" {
		// 195: «مش عارف» بتتقال لما مفيش أمر بناء معروف للمشروع ده، وبتسمّي السبب.
		out.Note = "مفيش حاجة أعرف أبنيها في المشروع ده: فيه package.json بس مفيش سكربت build ولا tsconfig.json . يعني مش عارف أبني المشروع ده"
		return out
	}
	if kind == "" {
		out.Note = "مفيش حاجة أعرف أبنيها في المشروع ده: مفيش go.mod ولا package.json ولا ملفات Python . يعني مش عارف أبني المشروع ده"
		return out
	}
	out.Kind = kind
	// 195: مكتبات Node قبل البناء
	if kind == "node" && !isDir(filepath.Join(root, "node_modules")) {
		ictx, icancel := context.WithTimeout(context.Background(), 5*time.Minute)
		icmd := hiddenCommandContext(ictx, npmBin(), "install", "--no-audit", "--no-fund")
		hideWindow(icmd)
		icmd.Dir = root
		ib, ierr := icmd.CombinedOutput()
		icancel()
		if ierr != nil {
			out.Cmd = npmBin() + " install"
			out.Note = "npm install فشل قبل البناء: " + firstLine(strings.TrimSpace(string(ib)))
			return out
		}
	}
	out.Cmd = strings.Join(argv, " ")
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := hiddenCommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = root
	b, err := cmd.CombinedOutput()
	out.Ms = time.Since(start).Milliseconds()
	txt := strings.TrimSpace(string(b))
	if len(txt) > 4000 {
		txt = txt[:4000] + "\n…"
	}
	out.Output = txt
	out.OK = err == nil
	if ctx.Err() == context.DeadlineExceeded {
		out.Note = "البناء خد أكتر من ٩٠ ثانية واتوقف."
	}
	return out
}

func (g *Gateway) autoBuildNow(project string) autoBuildOut {
	root := filepath.Join(g.P.Root, "projects", project)
	out := buildOnly(root)
	out.Project = project
	buildMu.Lock()
	lastBuild[project] = out
	buildMu.Unlock()
	return out
}

// autoBuildStep runs after a run reaches done, when the owner left the toggle on.
func (g *Gateway) autoBuildStep(project string) {
	if !g.getSettings().AutoBuild {
		return
	}
	// 175: البناء التلقائي كان بيشتغل في جوروتين عريان: panic فيه كان بيقتل البرنامج كله.
	g.safeGo("auto-build", project, func() {
		out := g.autoBuildNow(project)
		if g.Eng == nil {
			return
		}
		if out.Kind == "" {
			g.Eng.emit(project, "info", "البناء التلقائي", "", 0, out.Note)
			return
		}
		if out.OK {
			g.Eng.emit(project, "info", "البناء التلقائي", "", 0, "البناء نجح بعد ما الشغل خلص ("+out.Cmd+").")
			return
		}
		g.Eng.emit(project, "error", "البناء التلقائي", "", 0, "البناء فشل بعد ما الشغل خلص: "+firstLine(out.Output))
	})
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

func (g *Gateway) setAutoBuild(on bool) error {
	g.mu.Lock()
	s := g.settings
	s.AutoBuild = on
	g.settings = s
	g.mu.Unlock()
	return writeJSON(g.P.Settings(), s)
}

func (g *Gateway) handleAutoBuild(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "POST":
		var in struct {
			Project string `json:"project"`
			Enabled *bool  `json:"enabled"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		if in.Enabled != nil { // the toggle only, no build
			if err := g.setAutoBuild(*in.Enabled); err != nil {
				writeErr(w, 500, err.Error())
				return
			}
			jsonOut(w, map[string]any{"ok": true, "enabled": *in.Enabled})
			return
		}
		if !validProjectName(in.Project) {
			writeErr(w, 400, projectNameHint)
			return
		}
		jsonOut(w, map[string]any{"ok": true, "build": g.autoBuildNow(in.Project)})
	default:
		p := r.URL.Query().Get("project")
		buildMu.Lock()
		last, has := lastBuild[p]
		buildMu.Unlock()
		jsonOut(w, map[string]any{"enabled": g.getSettings().AutoBuild, "has": has, "build": last})
	}
}
