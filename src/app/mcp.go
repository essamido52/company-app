package app

// MCP-style add-ons: the app discovers MCP servers already configured on the machine
// (Claude Desktop, Cursor, Windsurf, plus its own config/mcp.json), asks each stdio
// server for its tool list over JSON-RPC, and shows everything on the dashboard.
// Results are cached for 5 minutes so page loads never wait on a slow server.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

type mcpTool struct {
	Name string `json:"name"`
	Desc string `json:"description,omitempty"`
}

type mcpServer struct {
	Name    string            `json:"name"`
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Source  string            `json:"source"` // which config file declared it
	Tools   []mcpTool         `json:"tools,omitempty"`
	Error   string            `json:"error,omitempty"`
}

type mcpState struct {
	mu         sync.Mutex
	Servers    []mcpServer
	At         time.Time
	Refreshing bool
	Calls      int       `json:"calls"` // engine tool calls made, all time (for /api/ops)
	LastCall   string    `json:"last_call,omitempty"`
	LastOK     bool      `json:"last_ok"`
	LastAt     time.Time `json:"last_at,omitempty"`
	LastDur    string    `json:"last_dur,omitempty"`
}

// mcpConfigPaths are the well-known config files other MCP clients use.
func mcpConfigPaths() []string {
	var out []string
	if cfg, err := os.UserConfigDir(); err == nil {
		out = append(out, filepath.Join(cfg, "Claude", "claude_desktop_config.json"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		out = append(out,
			filepath.Join(home, ".cursor", "mcp.json"),
			filepath.Join(home, ".codeium", "windsurf", "mcp_config.json"),
		)
	}
	return out
}

// mcpConfigPathsDiscovered generically finds ANY tool config on the machine that declares
// MCP servers, not only the named ones: it walks bounded roots (the user config dir and the
// home dir, depth <= 3, capped) and keeps every small .json that has a top-level mcpServers key.
func mcpConfigPathsDiscovered() []string {
	var roots []string
	if cfg, err := os.UserConfigDir(); err == nil {
		roots = append(roots, cfg)
	}
	if home, err := os.UserHomeDir(); err == nil {
		roots = append(roots, home)
	}
	const maxDirs, maxSize = 400, 1 << 18
	visited := 0
	seen := map[string]bool{}
	var out []string
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		if depth > 3 || visited >= maxDirs {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		visited++
		for _, e := range entries {
			p := filepath.Join(dir, e.Name())
			if e.IsDir() {
				walk(p, depth+1) // dotdirs and app dirs both can hold configs
				continue
			}
			if !strings.HasSuffix(strings.ToLower(e.Name()), ".json") || seen[p] {
				continue
			}
			if fi, err := e.Info(); err != nil || fi.Size() > maxSize {
				continue
			}
			b, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			var probe struct {
				Servers map[string]json.RawMessage `json:"mcpServers"`
			}
			if json.Unmarshal(b, &probe) == nil && len(probe.Servers) > 0 {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	for _, r := range roots {
		walk(r, 1)
	}
	return out
}

// mcpCommand maps npm shims to their Windows .cmd form; other commands run as-is.
func mcpCommand(c string) string {
	if runtime.GOOS == "windows" && (c == "npx" || c == "npm") {
		return c + ".cmd"
	}
	return c
}

type mcpServerDef struct {
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
}

// mcpQuery starts a stdio MCP server, does the initialize handshake and returns its tools.
func mcpQuery(command string, args []string, env map[string]string, timeout time.Duration) ([]mcpTool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, mcpCommand(command), args...)
	e := os.Environ()
	for k, v := range env {
		e = append(e, k+"="+v)
	}
	cmd.Env = e
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() {
		stdin.Close()
		cmd.Process.Kill()
		cmd.Wait()
	}()
	rd := bufio.NewReader(stdout)
	nextID := 0
	send := func(method string, params any) (int, error) {
		nextID++
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": nextID, "method": method, "params": params})
		_, err := stdin.Write(append(b, '\n'))
		return nextID, err
	}
	readResp := func(wantID int, out any) error {
		for { // the context timeout kills the process and ends the read, so no separate deadline
			line, err := rd.ReadBytes('\n')
			if err != nil {
				return errors.New("السيرفر قفل قبل ما يرد")
			}
			var msg struct {
				ID     *int            `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  json.RawMessage `json:"error"`
			}
			if json.Unmarshal(line, &msg) != nil || msg.ID == nil || *msg.ID != wantID {
				continue // noise or a notification
			}
			if len(msg.Error) > 0 {
				return errors.New("السيرفر رجّع خطأ في " + string(msg.Error))
			}
			if out != nil && len(msg.Result) > 0 {
				return json.Unmarshal(msg.Result, out)
			}
			return nil
		}
	}
	initID, err := send("initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "companyapp", "version": Version},
	})
	if err != nil {
		return nil, err
	}
	var initRes any
	if err := readResp(initID, &initRes); err != nil {
		return nil, err
	}
	nb, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	if _, err := stdin.Write(append(nb, '\n')); err != nil {
		return nil, err
	}
	listID, err := send("tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var list struct {
		Tools []mcpTool `json:"tools"`
	}
	if err := readResp(listID, &list); err != nil {
		return nil, err
	}
	return list.Tools, nil
}

// mcpRefresh scans every known config file and queries every declared server.
func (g *Gateway) mcpRefresh() {
	st := g.mcp
	st.mu.Lock()
	if st.Refreshing {
		st.mu.Unlock()
		return
	}
	st.Refreshing = true
	st.mu.Unlock()
	defer func() {
		st.mu.Lock()
		st.Refreshing = false
		st.mu.Unlock()
	}()
	var servers []mcpServer
	seen := map[string]bool{}
	paths := append(append(mcpConfigPaths(), mcpConfigPathsDiscovered()...), filepath.Join(g.P.Config(), "mcp.json"))
	seenPath := map[string]bool{}
	for _, path := range paths {
		if seenPath[path] {
			continue
		}
		seenPath[path] = true
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var cfg struct {
			Servers map[string]mcpServerDef `json:"mcpServers"`
		}
		if json.Unmarshal(b, &cfg) != nil {
			continue
		}
		for name, def := range cfg.Servers {
			if seen[name] || def.Command == "" {
				continue
			}
			seen[name] = true
			srv := mcpServer{Name: name, Command: def.Command, Args: def.Args, Env: def.Env, Source: filepath.Base(path)}
			tools, err := mcpQuery(def.Command, def.Args, def.Env, 8*time.Second)
			srv.Tools = tools
			if err != nil {
				srv.Error = err.Error()
			}
			servers = append(servers, srv)
		}
	}
	sort.Slice(servers, func(i, j int) bool { return servers[i].Name < servers[j].Name })
	st.mu.Lock()
	st.Servers, st.At = servers, time.Now()
	st.mu.Unlock()
	g.mcpMergeKnown(servers)
}

// mcpKnownPath is the persistent cache of every MCP server that ever answered with tools.
func (g *Gateway) mcpKnownPath() string { return filepath.Join(g.P.Data(), "mcp-known.json") }

// mcpMergeKnown makes discovery strictly additive: servers that answered with tools are
// remembered forever, and a later scan that misses them keeps them listed (marked as
// not seen in the last scan) instead of dropping them.
func (g *Gateway) mcpMergeKnown(fresh []mcpServer) {
	known := map[string]mcpServer{}
	readJSON(g.mcpKnownPath(), &known)
	freshNames := map[string]bool{}
	for _, s := range fresh {
		freshNames[s.Name] = true
		if s.Error == "" && len(s.Tools) > 0 {
			c := s
			c.Env = nil // never persist env values: they can hold keys
			known[s.Name] = c
		}
	}
	for name, s := range known {
		if !freshNames[name] {
			s.Error = "مش ظاهر في الفحص الأخير"
			fresh = append(fresh, s)
		}
	}
	writeJSON(g.mcpKnownPath(), known)
	sort.Slice(fresh, func(i, j int) bool { return fresh[i].Name < fresh[j].Name })
	st := g.mcp
	st.mu.Lock()
	st.Servers = fresh
	st.mu.Unlock()
}

func (g *Gateway) registerMCP(mux *http.ServeMux) {
	mux.HandleFunc("/api/tools", func(w http.ResponseWriter, r *http.Request) {
		st := g.mcp
		st.mu.Lock()
		servers := append([]mcpServer(nil), st.Servers...)
		stale := st.At.IsZero() || time.Since(st.At) > 5*time.Minute
		st.mu.Unlock()
		if stale {
			go g.mcpRefresh()
		}
		servers = append(servers, g.scoutRemote()...) // vetted remote add-ons from the scout
		for i := range servers {
			servers[i].Env = nil // env values can hold keys: never serve them
		}
		scanned := len(mcpConfigPaths()) + len(mcpConfigPathsDiscovered()) + 1 // +1: our own config/mcp.json
		jsonOut(w, map[string]any{"servers": servers, "scanned_configs": scanned,
			"local_services": probeLocalServices(localServiceProbes), "extensions": discoverExtensions()})
	})
}
