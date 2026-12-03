package app

// Stream F4: depsaudit. Inspired by osv-scanner. Reads go.mod, package.json and
// requirements*.txt, and (ONLY when the owner explicitly opted in, off by default)
// asks OSV about them. What leaves the machine: package name, ecosystem and
// version. Nothing else (no paths, no code, no project name).

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var osvEndpoint = "https://api.osv.dev/v1/querybatch"

type Dep struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Ecosystem string `json:"ecosystem"`
	Source    string `json:"source"`
}

type DepVuln struct {
	Dep
	IDs []string `json:"vulns"`
}

type DepReport struct {
	Project string    `json:"project,omitempty"`
	Deps    []Dep     `json:"deps"`
	Vulns   []DepVuln `json:"vulnerable"`
	Online  bool      `json:"queried_osv"`
	Notes   []string  `json:"notes"`
}

var reReq = regexp.MustCompile(`^([A-Za-z0-9._\-]+)\s*(?:\[[^\]]*\])?\s*==\s*([A-Za-z0-9._\-+]+)`)

func DepsParseGoMod(b []byte, src string) []Dep {
	var out []Dep
	in := false
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if i := strings.Index(l, "//"); i >= 0 {
			l = strings.TrimSpace(l[:i])
		}
		switch {
		case strings.HasPrefix(l, "require ("):
			in = true
		case l == ")":
			in = false
		case in || strings.HasPrefix(l, "require "):
			f := strings.Fields(strings.TrimPrefix(l, "require "))
			if len(f) >= 2 && strings.HasPrefix(f[1], "v") {
				out = append(out, Dep{f[0], strings.TrimPrefix(f[1], "v"), "Go", src})
			}
		}
	}
	return out
}

func DepsParsePackageJSON(b []byte, src string) []Dep {
	var pj struct {
		D  map[string]string `json:"dependencies"`
		DD map[string]string `json:"devDependencies"`
	}
	if json.Unmarshal(b, &pj) != nil {
		return nil
	}
	var out []Dep
	for _, m := range []map[string]string{pj.D, pj.DD} {
		for n, v := range m {
			v = strings.TrimLeft(strings.TrimSpace(v), "^~=v<> ")
			if v == "" || !regexp.MustCompile(`^\d+(\.\d+){0,2}([-+][\w.\-]+)?$`).MatchString(v) {
				continue // ranges like * or git urls have no exact version to ask about
			}
			out = append(out, Dep{n, v, "npm", src})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func DepsParseRequirements(b []byte, src string) []Dep {
	var out []Dep
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if m := reReq.FindStringSubmatch(l); m != nil {
			out = append(out, Dep{m[1], m[2], "PyPI", src})
		}
	}
	return out
}

func DepsCollect(dir string) []Dep {
	var deps []Dep
	for _, p := range fWalk(dir, map[string]bool{".mod": true, ".json": true, ".txt": true}, 2<<20) {
		base := filepath.Base(p)
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		rel := fRel(dir, p)
		switch {
		case base == "go.mod":
			deps = append(deps, DepsParseGoMod(b, rel)...)
		case base == "package.json":
			deps = append(deps, DepsParsePackageJSON(b, rel)...)
		case strings.HasPrefix(base, "requirements") && strings.HasSuffix(base, ".txt"):
			deps = append(deps, DepsParseRequirements(b, rel)...)
		}
	}
	return deps
}

// DepsQueryOSV sends ONLY name, ecosystem and version.
func DepsQueryOSV(ctx context.Context, c httpDoer, deps []Dep) ([]DepVuln, error) {
	type pkg struct {
		Name      string `json:"name"`
		Ecosystem string `json:"ecosystem"`
	}
	type q struct {
		Package pkg    `json:"package"`
		Version string `json:"version"`
	}
	var qs []q
	for _, d := range deps {
		qs = append(qs, q{pkg{d.Name, d.Ecosystem}, d.Version})
	}
	var out []DepVuln
	for s := 0; s < len(qs); s += 500 {
		e := min(s+500, len(qs))
		body, _ := json.Marshal(map[string]any{"queries": qs[s:e]})
		req, _ := http.NewRequestWithContext(ctx, "POST", osvEndpoint, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.Do(req)
		if err != nil {
			return nil, err
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if resp.StatusCode != 200 {
			return nil, fmt.Errorf("OSV رجّع %d", resp.StatusCode)
		}
		var r struct {
			Results []struct {
				Vulns []struct {
					ID string `json:"id"`
				} `json:"vulns"`
			} `json:"results"`
		}
		if err := json.Unmarshal(raw, &r); err != nil || len(r.Results) != e-s {
			return nil, fmt.Errorf("رد OSV مش مفهوم")
		}
		for i, res := range r.Results {
			if len(res.Vulns) == 0 {
				continue
			}
			v := DepVuln{Dep: deps[s+i]}
			for _, x := range res.Vulns {
				v.IDs = append(v.IDs, x.ID)
			}
			out = append(out, v)
		}
	}
	return out, nil
}

func (g *Gateway) depsClient() httpDoer {
	if g.client != nil {
		return g.client
	}
	return &http.Client{Timeout: 25 * time.Second}
}

func (g *Gateway) DepsAudit(ctx context.Context, dir string) DepReport {
	rep := DepReport{Deps: DepsCollect(dir), Vulns: []DepVuln{}, Notes: []string{}}
	if len(rep.Deps) == 0 {
		rep.Notes = append(rep.Notes, "مفيش go.mod ولا package.json ولا requirements.txt فيها إصدارات ثابتة، مفيش حاجة تتفحص.")
		return rep
	}
	if !g.fOptin("depsaudit") {
		rep.Notes = append(rep.Notes, "فحص الثغرات (OSV) مقفول عندك. لو عايزه، فعّله من POST /api/f/optin بـ feature=depsaudit. هيبعت أسماء وإصدارات الحزم بس. دي قايمة الحزم اللي لقيناها محليًا.")
		return rep
	}
	v, err := DepsQueryOSV(ctx, g.depsClient(), rep.Deps)
	if err != nil {
		rep.Notes = append(rep.Notes, "مقدرناش نوصل لـ OSV دلوقتي ("+err.Error()+"). جرب تاني لما النت يبقى متاح.")
		return rep
	}
	rep.Online = true
	rep.Vulns = v
	return rep
}

func (g *Gateway) registerDepsaudit(mux *http.ServeMux) {
	mux.HandleFunc("/api/depsaudit", func(w http.ResponseWriter, r *http.Request) {
		p, dir, ok := g.fProject(w, r)
		if !ok {
			return
		}
		rep := g.DepsAudit(r.Context(), dir)
		rep.Project = p
		msg := "لقينا " + itoa(len(rep.Deps)) + " حزمة."
		if rep.Online {
			msg += " منها " + itoa(len(rep.Vulns)) + " فيها ثغرات معروفة."
		}
		jsonOut(w, map[string]any{"ok": true, "report": rep, "summary": msg, "enabled": g.fOptin("depsaudit")})
	})
}
