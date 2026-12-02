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
	time.Sleep(5 * time.Second)
	for {
		g.mu.Lock()
		nAcc := len(g.Accounts)
		g.mu.Unlock()
		g.tryDetectGateway()    // always: new local gateways get added by themselves
		g.maybeImportOpenCode() // absorb OpenCode providers/keys/models when its config changes
		if nAcc > 0 {
			g.probe.mu.Lock()
			running := g.probe.Running
			g.mu.Lock()
			stale := g.lastProbe.IsZero() || time.Since(g.lastProbe) > 24*time.Hour
			g.mu.Unlock()
			g.probe.mu.Unlock()
			if !running && stale {
				g.probe.mu.Lock()
				g.probe.Running = true
				g.probe.mu.Unlock()
				g.mu.Lock()
				g.lastProbe = time.Now()
				g.mu.Unlock()
				g.saveState()
				go func() {
					g.ProbeAll(g.probe)
					g.maybeBench()
				}()
			}
		}
		time.Sleep(time.Minute)
	}
}

// maybeBench starts the quality benchmark once results are stale, after a successful probe.
func (g *Gateway) maybeBench() {
	if _, _, ran := run(os.TempDir(), 5*time.Second, "node", "--version"); !ran {
		return // the benchmark needs Node.js; the env card already asks for it
	}
	stale := true
	if fi, err := os.Stat(g.benchPath()); err == nil && time.Since(fi.ModTime()) < 24*time.Hour {
		stale = false
	}
	g.benchSt.mu.Lock()
	defer g.benchSt.mu.Unlock()
	if g.benchSt.Running || !stale {
		return
	}
	g.benchSt.Running = true
	go g.BenchAll(g.benchSt)
}

var keyRe = regexp.MustCompile(`(?i)["']?(?:api[-_]?key|api[-_]?token|auth[-_]?token|access[-_]?token|key|token|secret)["']?\s*[:=]\s*["']?([A-Za-z0-9_\-]{8,})`)

// routerKeys scrapes API keys out of the local 9Router config files (json/yaml/env).
func routerKeys() []string {
	home, _ := os.UserHomeDir()
	cfg, _ := os.UserConfigDir()
	dirs := []string{
		filepath.Join(cfg, "9router"), filepath.Join(cfg, "9Router"),
		filepath.Join(home, ".9router"), filepath.Join(home, ".config", "9router"),
	}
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
			keys = append(keys, routerKeys()...)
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
