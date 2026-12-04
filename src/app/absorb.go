package app

// Tool absorption: import providers, models and keys from other local AI tools'
// configs (OpenCode today) into the app's own encrypted account store, so the app
// runs everything itself and the originals can be deleted. Import only reads the
// other tool's config; it never sends those keys anywhere except the provider they
// belong to. Runs by itself: once at startup, then whenever the config file changes.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type importResult struct {
	When      string   `json:"when"`
	Source    string   `json:"source"`
	Keys      int      `json:"keys"`
	Models    int      `json:"models"`
	Providers []string `json:"providers,omitempty"`
	Notes     []string `json:"notes,omitempty"`
}

func (g *Gateway) importPath() string { return filepath.Join(g.P.Data(), "import.json") }

func (g *Gateway) saveImport(r importResult) {
	g.mu.Lock()
	g.lastImport = r
	g.mu.Unlock()
	os.MkdirAll(g.P.Data(), 0o755)
	writeJSON(g.importPath(), r)
}

func (g *Gateway) loadImport() {
	var r importResult
	if readJSON(g.importPath(), &r) == nil {
		g.mu.Lock()
		g.lastImport = r
		g.mu.Unlock()
	}
}

// openCodeConfigs returns the OpenCode config files that exist on this machine.
func openCodeConfigs() []string {
	home, _ := os.UserHomeDir()
	cfg, _ := os.UserConfigDir()
	var out []string
	seen := map[string]bool{}
	for _, p := range []string{
		filepath.Join(cfg, "opencode", "opencode.json"),
		filepath.Join(cfg, "opencode", "opencode.jsonc"),
		filepath.Join(home, ".config", "opencode", "opencode.json"),
		filepath.Join(home, ".config", "opencode", "opencode.jsonc"),
		filepath.Join(home, ".opencode", "opencode.json"),
	} {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && !seen[filepath.Clean(p)] {
			seen[filepath.Clean(p)] = true
			out = append(out, p)
		}
	}
	return out
}

// stripJSONC removes // and /* */ comments outside strings (OpenCode allows them).
func stripJSONC(b []byte) []byte {
	out := make([]byte, 0, len(b))
	inStr := false
	esc := false
	for i := 0; i < len(b); i++ {
		c := b[i]
		if inStr {
			out = append(out, c)
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			out = append(out, c)
			continue
		}
		if c == '/' && i+1 < len(b) && b[i+1] == '/' {
			for i < len(b) && b[i] != '\n' {
				i++
			}
			if i < len(b) {
				out = append(out, b[i])
			}
			continue
		}
		if c == '/' && i+1 < len(b) && b[i+1] == '*' {
			i += 2
			for i+1 < len(b) && !(b[i] == '*' && b[i+1] == '/') {
				i++
			}
			i++
			continue
		}
		out = append(out, c)
	}
	return out
}

type openCodeFile struct {
	Provider map[string]struct {
		Name    string `json:"name"`
		Options struct {
			APIKey  string `json:"apiKey"`
			BaseURL string `json:"baseURL"`
		} `json:"options"`
		Models map[string]json.RawMessage `json:"models"`
	} `json:"provider"`
}

func normBase(u string) string {
	u = strings.TrimSpace(strings.ToLower(u))
	u = strings.TrimSuffix(u, "/")
	u = strings.TrimSuffix(u, "/v1")
	return u
}

// importOpenCode reads every OpenCode config and absorbs its providers: a provider
// whose baseURL matches a known provider becomes an account there, anything else
// becomes a custom gateway account. Model lists merge on top (strictly additive).
// Safe to call repeatedly: a key that is already imported is skipped.
func (g *Gateway) importOpenCode() importResult {
	res := importResult{When: time.Now().Format("2006-01-02 15:04")}
	files := openCodeConfigs()
	if len(files) == 0 {
		res.Notes = append(res.Notes, "مفيش OpenCode متسطب على الجهاز ده")
		g.saveImport(res)
		return res
	}
	res.Source = "OpenCode"
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil || len(b) > 4<<20 {
			continue
		}
		var oc openCodeFile
		if err := json.Unmarshal(stripJSONC(b), &oc); err != nil {
			res.Notes = append(res.Notes, "ملف مش مقروء: "+filepath.Base(f))
			continue
		}
		for pid, pe := range oc.Provider {
			key := strings.TrimSpace(pe.Options.APIKey)
			base := strings.TrimSpace(pe.Options.BaseURL)
			if key == "" {
				continue
			}
			g.mu.Lock()
			dup := false
			for _, a := range g.Accounts {
				if a.Key == key {
					dup = true
				}
			}
			g.mu.Unlock()
			var p Provider
			var ok bool
			var extra map[string]string
			g.mu.Lock()
			provs := append([]Provider(nil), g.Providers...)
			g.mu.Unlock()
			for _, kp := range provs {
				if kp.ID == pid || (base != "" && normBase(kp.BaseURL) == normBase(base) && kp.ID != "custom") {
					p, ok = kp, true
					break
				}
			}
			if !ok && base != "" && (strings.HasPrefix(base, "http://") || strings.HasPrefix(base, "https://")) {
				p, ok = g.provByID("custom")
				extra = map[string]string{"base_url": base}
			}
			if !ok {
				res.Notes = append(res.Notes, "مزوّد مش معروف ومفيش baseURL: "+pid)
				continue
			}
			if dup {
				continue
			}
			label := "OpenCode: " + pid
			if pe.Name != "" {
				label = "OpenCode: " + pe.Name
			}
			if _, msg, _, err := g.addAccount(p, label, key, extra); err == nil {
				res.Keys++
				res.Providers = append(res.Providers, p.ID)
				_ = msg
			}
			if len(pe.Models) > 0 {
				var names []string
				for m := range pe.Models {
					names = append(names, m)
				}
				u, d := g.filterUseful(names)
				g.mu.Lock()
				before := len(g.Models[p.ID])
				g.Models[p.ID] = mergeModels(g.Models[p.ID], u)
				g.DesignModels[p.ID] = mergeModels(g.DesignModels[p.ID], d)
				res.Models += len(g.Models[p.ID]) - before
				g.mu.Unlock()
			}
		}
	}
	g.mu.Lock()
	writeJSON(g.P.ModelCache(), g.Models)
	writeJSON(g.designPath(), g.DesignModels)
	g.mu.Unlock()
	if res.Keys > 0 {
		g.mu.Lock()
		g.lastProbe = time.Time{} // force a probe right away
		g.mu.Unlock()
	}
	res.Notes = append(res.Notes, fmt.Sprintf("اتستورد %d مفتاح و%d موديل من OpenCode", res.Keys, res.Models))
	g.saveImport(res)
	return res
}

// maybeImportOpenCode re-imports when the config changed (checked from autoSetup).
func (g *Gateway) maybeImportOpenCode() {
	sig := ""
	for _, f := range openCodeConfigs() {
		if fi, err := os.Stat(f); err == nil {
			sig += fmt.Sprintf("%s:%d;", f, fi.ModTime().UnixNano())
		}
	}
	g.mu.Lock()
	changed := sig != g.importSig
	if changed {
		g.importSig = sig
	}
	g.mu.Unlock()
	if changed && sig != "" {
		g.importOpenCode()
	}
}
