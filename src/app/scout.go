package app

// Continuous discovery: the app is online 24/7, so on a schedule it scouts for new free
// stuff and adds what is safe by itself:
//   - new free models on the existing accounts (a fresh model list picks them up)
//   - vetted remote MCP add-ons (bundled allowlist, https only, read-only handshake:
//     initialize + tools/list, never a tool call, never any credentials)
//
// The vetted list lives in the binary and grows through app updates, so nothing
// unvetted is ever fetched or installed at runtime. Everything shows in /api/ops.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type remoteMCPDef struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Desc string `json:"desc"`
}

// vettedRemoteMCP is the allowlist of free, no-auth, read-only remote MCP servers,
// each verified against its publisher's official docs before being added here.
var vettedRemoteMCP = []remoteMCPDef{
	{Name: "DeepWiki", URL: "https://mcp.deepwiki.com/mcp", Desc: "قراءة وثائق أي repo عام على GitHub والسؤال عنها (رسمي من Devin، مجاني بدون مفتاح)"},
	{Name: "Cloudflare Docs", URL: "https://docs.mcp.cloudflare.com/mcp", Desc: "بحث في وثائق Cloudflare الرسمية (رسمي من Cloudflare، مجاني بدون مفتاح)"},
}

type scoutState struct {
	mu      sync.Mutex
	Running bool        `json:"running"`
	LastRun string      `json:"last_run,omitempty"`
	Finds   []string    `json:"finds,omitempty"`
	Remote  []mcpServer `json:"remote,omitempty"`
}

// scoutHTTPClient is a var so tests point the scout at local servers.
var scoutHTTPClient = &http.Client{Timeout: 20 * time.Second}

// mcpRemoteQuery talks streamable-HTTP MCP: POST JSON-RPC, accept either a plain JSON
// response or an SSE stream, carry the session id between calls. Read-only handshake only.
func mcpRemoteQuery(url string) ([]mcpTool, error) {
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://127.0.0.1") && !strings.HasPrefix(url, "http://localhost") {
		return nil, errors.New("مصادر MCP البعيدة https بس")
	}
	session := ""
	call := func(method string, params any, wantID bool) (json.RawMessage, error) {
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
		req, _ := http.NewRequest("POST", url, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if session != "" {
			req.Header.Set("Mcp-Session-Id", session)
		}
		resp, err := scoutHTTPClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if h := resp.Header.Get("Mcp-Session-Id"); h != "" {
			session = h
		}
		if resp.StatusCode == 202 { // notification accepted, no body
			io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
			return nil, nil
		}
		if resp.StatusCode != 200 {
			return nil, fmt.Errorf("السيرفر رد بـ %d", resp.StatusCode)
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
			raw = sseData(raw)
		}
		if len(raw) == 0 {
			return nil, nil
		}
		var msg struct {
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if json.Unmarshal(raw, &msg) != nil {
			return nil, errors.New("رد الـMCP مش مفهوم")
		}
		if len(msg.Error) > 0 {
			return nil, errors.New("السيرفر رفض " + method)
		}
		return msg.Result, nil
	}
	if _, err := call("initialize", map[string]any{
		"protocolVersion": "2025-03-26",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "companyapp", "version": Version},
	}, true); err != nil {
		return nil, err
	}
	call("notifications/initialized", nil, false) //nolint: best-effort
	res, err := call("tools/list", map[string]any{}, true)
	if err != nil {
		return nil, err
	}
	var list struct {
		Tools []mcpTool `json:"tools"`
	}
	if len(res) > 0 {
		json.Unmarshal(res, &list)
	}
	return list.Tools, nil
}

// sseData joins the data: payloads of an SSE stream.
func sseData(raw []byte) []byte {
	var out []byte
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "data:") {
			out = append(out, strings.TrimSpace(strings.TrimPrefix(line, "data:"))...)
		}
	}
	return out
}

// scoutPass runs one discovery round: refresh free model lists (new free models become
// usable by themselves) and query the vetted remote MCP add-ons.
func (g *Gateway) scoutPass() {
	sc := g.scout
	sc.mu.Lock()
	if sc.Running {
		sc.mu.Unlock()
		return
	}
	sc.Running = true
	sc.mu.Unlock()
	defer func() {
		sc.mu.Lock()
		sc.Running = false
		sc.LastRun = time.Now().Format("15:04")
		sc.mu.Unlock()
	}()

	var finds []string

	g.mu.Lock()
	before := map[string]int{}
	for id, ms := range g.Models {
		before[id] = len(ms)
	}
	g.mu.Unlock()
	g.RefreshModels()
	g.mu.Lock()
	for id, ms := range g.Models {
		if d := len(ms) - before[id]; d > 0 {
			finds = append(finds, fmt.Sprintf("%s: %d موديل مجاني جديد", id, d))
		}
	}
	g.mu.Unlock()

	sc.mu.Lock()
	prev := map[string]mcpServer{}
	for _, s := range sc.Remote {
		prev[s.Name] = s
	}
	sc.mu.Unlock()
	var remote []mcpServer
	for _, def := range vettedRemoteMCP {
		srv := mcpServer{Name: def.Name, Command: def.URL, Source: "بعيد (موثوق)"}
		tools, err := mcpRemoteQuery(def.URL)
		srv.Tools = tools
		if err != nil {
			// strictly additive: a failed pass never removes a server that worked before
			if old, ok := prev[def.Name]; ok && old.Error == "" {
				old.Error = "مش متاح في الجولة الأخيرة"
				remote = append(remote, old)
				continue
			}
			if isNetErr(err) {
				srv.Error = "مفيش نت أو الـDNS واقع دلوقتي، الاستكشاف هيعيد المحاولة لوحده"
			} else {
				srv.Error = err.Error()
			}
		} else {
			finds = append(finds, fmt.Sprintf("إضافة %s: %d أداة", def.Name, len(tools)))
		}
		remote = append(remote, srv)
	}

	sc.mu.Lock()
	sc.Finds = finds
	sc.Remote = remote
	sc.mu.Unlock()
	writeJSON(g.scoutPath(), map[string]any{"remote": remote, "last_run": time.Now().Format("15:04")})
}

func (g *Gateway) scoutPath() string { return filepath.Join(g.P.Data(), "scout.json") }

// loadScout restores the last-known-good remote add-ons across restarts.
func (g *Gateway) loadScout() {
	var f struct {
		Remote  []mcpServer `json:"remote"`
		LastRun string      `json:"last_run"`
	}
	if readJSON(g.scoutPath(), &f) != nil {
		return
	}
	g.scout.mu.Lock()
	g.scout.Remote, g.scout.LastRun = f.Remote, f.LastRun
	g.scout.mu.Unlock()
}

// scoutLoop runs the discovery pass at start and then every 6 hours, forever.
func (g *Gateway) scoutLoop() {
	time.Sleep(2 * time.Minute) // let the gateway and probe settle first
	for {
		g.scoutPass()
		time.Sleep(6 * time.Hour)
	}
}

// scoutRemote returns the latest vetted remote add-ons.
func (g *Gateway) scoutRemote() []mcpServer {
	g.scout.mu.Lock()
	defer g.scout.mu.Unlock()
	return append([]mcpServer(nil), g.scout.Remote...)
}

// localService is a dev/AI service already running on the machine that the app can use.
type localService struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Up      bool   `json:"up"`
	Checked string `json:"checked"` // when this connection test was made
}

// localServiceProbe is one well-known localhost service: name, port, and a cheap path.
type localServiceProbe struct {
	Name string
	Port int
	Path string
}

// localServiceProbes is the vetted list of local AI/dev services we recognize. Additive:
// new entries arrive with app updates, nothing is ever removed.
var localServiceProbes = []localServiceProbe{
	{"Ollama", 11434, "/api/version"},
	{"LM Studio", 1234, "/v1/models"},
	{"Jan", 1337, "/v1/models"},
	{"9Router", 20128, "/v1/models"},
	{"Docker API", 2375, "/version"},
}

// probeLocalServices checks each known localhost port once, in parallel, with a hard
// 600ms cap per service so a dead port never stalls a page. Any HTTP answer, even a 401,
// means the service is there.
func probeLocalServices(probes []localServiceProbe) []localService {
	out := make([]localService, len(probes))
	var wg sync.WaitGroup
	for i, p := range probes {
		wg.Add(1)
		go func(i int, p localServiceProbe) {
			defer wg.Done()
			u := fmt.Sprintf("http://127.0.0.1:%d%s", p.Port, p.Path)
			svc := localService{Name: p.Name, URL: fmt.Sprintf("http://127.0.0.1:%d", p.Port), Checked: time.Now().Format("15:04:05")}
			cl := &http.Client{Timeout: 600 * time.Millisecond}
			if resp, err := cl.Get(u); err == nil {
				resp.Body.Close()
				svc.Up = true
			}
			out[i] = svc
		}(i, p)
	}
	wg.Wait()
	return out
}

// discoverExtensions lists editor extensions actually installed on the machine
// (VS Code and Cursor extension folders), names only, capped.
func discoverExtensions() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, dir := range []string{filepath.Join(home, ".vscode", "extensions"), filepath.Join(home, ".cursor", "extensions")} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || len(out) >= 200 {
				continue
			}
			name := e.Name()
			if i := strings.LastIndex(name, "-"); i > 0 { // strip the trailing -version
				name = name[:i]
			}
			if !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	sort.Strings(out)
	return out
}
