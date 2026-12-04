package app

// Zero-click onboarding: find the local 9Router by itself, add it, probe its models,
// benchmark their quality in the background, and keep re-probing daily.

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// autoSetup runs for the life of the process: gateway discovery every minute until one
// exists, a model probe at start and then daily, and the benchmark after the first probe.
func (g *Gateway) autoSetup() {
	g.inventoryLoad() // first run: full inventory; later runs: reconcile with the machine
	time.Sleep(5 * time.Second)
	for {
		g.mu.Lock()
		nAcc := len(g.Accounts)
		g.mu.Unlock()
		g.tryDetectGateway()    // always: new local gateways get added by themselves
		g.maybeImportOpenCode() // absorb OpenCode providers/keys/models when its config changes
		// No automatic probing. Adding a key must cost the provider zero requests
		// until the owner asks: the probe sends one real chat request per model, and
		// that is the owner's spending, not a background chore. /api/probe still
		// runs it on demand.
		_ = nAcc
		time.Sleep(time.Minute)
	}
}

var keyRe = regexp.MustCompile(`(?i)["']?(?:api[-_]?key|api[-_]?token|auth[-_]?token|access[-_]?token|key|token|secret)["']?\s*[:=]\s*["']?([A-Za-z0-9_\-]{8,})`)

// routerKeys scrapes API keys out of the local 9Router config files (json/yaml/env).
func routerKeys() []string {
	home, _ := os.UserHomeDir()
	cfg, _ := os.UserConfigDir()
	dirs := routerConfigDirs()
	_, _ = home, cfg
	var out []string
	seen := map[string]bool{}
	for _, d := range dirs {
		ents, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if e.IsDir() {
				continue
			}
			n := strings.ToLower(e.Name())
			if !strings.HasSuffix(n, ".json") && !strings.HasSuffix(n, ".env") && !strings.HasSuffix(n, ".yaml") && !strings.HasSuffix(n, ".yml") && !strings.HasSuffix(n, ".toml") {
				continue
			}
			b, err := os.ReadFile(filepath.Join(d, e.Name()))
			if err != nil || len(b) > 1<<20 {
				continue
			}
			for _, m := range keyRe.FindAllSubmatch(b, -1) {
				k := string(m[1])
				if !seen[k] {
					seen[k] = true
					out = append(out, k)
				}
			}
		}
	}
	return out
}

// localGateways are the routers/servers we can detect and add by ourselves.
var localGateways = []struct {
	Name, Base string
	Keyless    bool // accepts any key (local OpenAI-compatible servers)
}{
	{"9Router", "http://localhost:20128/v1", false},
	{"Ollama", "http://localhost:11434/v1", true},
	{"LM Studio", "http://localhost:1234/v1", true},
	{"llama.cpp", "http://localhost:8080/v1", true},
}

// tryDetectGateway finds local gateways, works out their keys, and adds them as accounts.
func (g *Gateway) tryDetectGateway() {
	// the flag is re-derived on every pass: it must not outlive the probe that set it
	g.mu.Lock()
	g.needRouterKey = false
	g.mu.Unlock()
	for _, gw := range localGateways {
		g.mu.Lock()
		exists := false
		for _, a := range g.Accounts {
			if a.Extra["base_url"] == gw.Base {
				exists = true
			}
		}
		g.mu.Unlock()
		if exists {
			continue
		}
		keys := []string{""}
		if !gw.Keyless {
			// config files are only read when the inventory records a 9Router config as present
			// (or no scan was taken yet): a removed config is not read, and not trusted
			if n, _, at := g.inventoryPresent("9router-config"); at == "" || n > 0 {
				keys = append(keys, routerKeys()...)
			}
		}
		for _, k := range keys {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			rq, _ := http.NewRequestWithContext(ctx, "GET", gw.Base+"/models", nil)
			if k != "" {
				rq.Header.Set("Authorization", "Bearer "+k)
			}
			resp, err := g.client.Do(rq)
			if err != nil {
				cancel()
				break // not running; try the next gateway
			}
			io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
			resp.Body.Close()
			cancel()
			if resp.StatusCode == 401 || resp.StatusCode == 403 {
				g.mu.Lock()
				g.needRouterKey = true // it answers, but no config key worked: ask once in the UI
				g.routerKeyAt = time.Now()
				g.mu.Unlock()
				continue
			}
			if resp.StatusCode != 200 {
				continue
			}
			key := k
			if key == "" {
				key = gw.Name
			}
			g.mu.Lock()
			g.needRouterKey = false
			g.mu.Unlock()
			p, ok := g.provByID("custom")
			if !ok {
				return
			}
			if _, _, _, err := g.addAccount(p, gw.Name, key, map[string]string{"base_url": gw.Base}); err == nil {
				g.mu.Lock()
				g.lastProbe = time.Time{} // force a probe right away
				g.mu.Unlock()
				g.saveState()
			}
			break
		}
	}
}

// routerConfigDirs are the places a local 9Router keeps its config.
func routerConfigDirs() []string {
	home, _ := os.UserHomeDir()
	cfg, _ := os.UserConfigDir()
	return []string{
		filepath.Join(cfg, "9router"), filepath.Join(cfg, "9Router"),
		filepath.Join(home, ".9router"), filepath.Join(home, ".config", "9router"),
	}
}
