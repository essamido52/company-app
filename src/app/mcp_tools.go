package app

// Engine use of MCP tools: while building, a model can ask for information from a
// discovered, vetted MCP server (docs lookup etc.). It writes a marker in its reply,
// the engine runs the call against that exact server and tool, feeds the result back,
// and asks for the final files. Strict rules keep this safe and visible:
//   - only servers that already answered a handshake (local scan or vetted remote
//     allowlist) and only tools they advertised; nothing new appears by magic
//   - one tool round per attempt, at most mcpMaxCallsPerRound calls, 15s each,
//     results capped so a bad server can never flood the context
//   - every call is counted and shown in /api/ops and in the project event feed

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

const (
	mcpMaxCallsPerRound = 3
	mcpCallTimeout      = 15 * time.Second
	mcpMaxResult        = 8000
)

// toolMarkerRe matches the request a model writes:
//
//	<<TOOL: server/tool>>
//	{"arg": "value"}
//	<<END>>
var toolMarkerRe = regexp.MustCompile("(?s)<<TOOL:\\s*([^\n/>]+)/([^\n>]+?)\\s*>>\\s*(.*?)<<END>>")

// mcpToolRef is one usable tool on one known server.
type mcpToolRef struct {
	Server  string
	Tool    string
	Desc    string
	Remote  bool   // true: vetted remote https server; false: local stdio
	URL     string // remote
	Command string // stdio
	Args    []string
	Env     map[string]string
}

// mcpUsableTools lists every tool the engine may call right now: tools from servers
// that answered the last scan plus the vetted remote add-ons. Additive only.
func (g *Gateway) mcpUsableTools() []mcpToolRef {
	var out []mcpToolRef
	add := func(s mcpServer) {
		if s.Error != "" || len(s.Tools) == 0 {
			return
		}
		for _, t := range s.Tools {
			ref := mcpToolRef{Server: s.Name, Tool: t.Name, Desc: t.Desc}
			if strings.HasPrefix(s.Command, "http") {
				ref.Remote, ref.URL = true, s.Command
			} else {
				ref.Command, ref.Args, ref.Env = s.Command, s.Args, s.Env
			}
			out = append(out, ref)
		}
	}
	g.mcp.mu.Lock()
	local := append([]mcpServer(nil), g.mcp.Servers...)
	g.mcp.mu.Unlock()
	for _, s := range local {
		add(s)
	}
	for _, s := range g.scoutRemote() {
		add(s)
	}
	return out
}

// findTool resolves a model-requested server/tool against the usable list.
func (g *Gateway) findTool(server, tool string) (mcpToolRef, bool) {
	for _, ref := range g.mcpUsableTools() {
		if strings.EqualFold(ref.Server, strings.TrimSpace(server)) && ref.Tool == strings.TrimSpace(tool) {
			return ref, true
		}
	}
	return mcpToolRef{}, false
}

// mcpToolsPrompt describes the available tools and the exact request syntax, or
// returns "" when nothing is usable (the builder then works exactly as before).
func (g *Gateway) mcpToolsPrompt() string {
	refs := g.mcpUsableTools()
	if len(refs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("أدوات معلومات خارجية متاحة (MCP). لو محتاج معلومة من مصدر خارجي (توثيق مكتبة، مرجع API)، اطلبها قبل كتابة الملفات بالشكل ده بالظبط في سطر لوحده:\n")
	b.WriteString("<<TOOL: اسم_السيرفر/اسم_الأداة>>\n{\"arg\":\"value\"}\n<<END>>\n")
	b.WriteString("هيرجعلك رد الأداة وبعدها هتكمل وترد بالملفات النهائية بالشكل المتفق عليه. متطلبش أكتر من " + fmt.Sprint(mcpMaxCallsPerRound) + " أدوات في المرة الواحدة.\nالأدوات المتاحة:\n")
	for _, ref := range refs {
		d := ref.Desc
		if d == "" {
			d = "بدون وصف"
		}
		b.WriteString("- " + ref.Server + "/" + ref.Tool + ": " + d + "\n")
	}
	return b.String()
}

type mcpToolRequest struct {
	Server, Tool string
	Args         string
}

// parseToolRequests pulls the tool markers out of a model reply. The remaining text
// is returned separately; malformed markers stay in the text and are ignored.
func parseToolRequests(out string) (string, []mcpToolRequest) {
	var reqs []mcpToolRequest
	clean := toolMarkerRe.ReplaceAllStringFunc(out, func(m string) string {
		sub := toolMarkerRe.FindStringSubmatch(m)
		args := strings.TrimSpace(sub[3])
		if args == "" {
			args = "{}"
		}
		var js map[string]any
		if json.Unmarshal([]byte(args), &js) != nil {
			return m // not JSON: leave it, the bad-output checks will complain if needed
		}
		reqs = append(reqs, mcpToolRequest{Server: strings.TrimSpace(sub[1]), Tool: strings.TrimSpace(sub[2]), Args: args})
		return ""
	})
	return strings.TrimSpace(clean), reqs
}

// mcpCallTool runs one vetted tool call and records the outcome for /api/ops.
func (g *Gateway) mcpCallTool(ctx context.Context, ref mcpToolRef, argsJSON string) (string, error) {
	var args map[string]any
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
		return "", errors.New("وسائط الأداة مش JSON صحيح")
	}
	start := time.Now()
	var res string
	var err error
	if ref.Remote {
		res, err = mcpRemoteCall(ctx, ref.URL, ref.Tool, args)
	} else {
		res, err = mcpStdioCall(ctx, ref, args)
	}
	if err == nil && len(res) > mcpMaxResult {
		res = res[:mcpMaxResult] + "\n...(اتقطعت عند الحد)"
	}
	g.mcp.mu.Lock()
	g.mcp.Calls++
	g.mcp.LastCall = ref.Server + "/" + ref.Tool
	g.mcp.LastOK = err == nil
	g.mcp.LastAt = time.Now()
	g.mcp.LastDur = time.Since(start).Round(time.Millisecond).String()
	g.mcp.mu.Unlock()
	return res, err
}

// mcpToolText pulls the text out of a tools/call result (content array of text blocks).
func mcpToolText(result json.RawMessage) (string, error) {
	var r struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(result, &r); err != nil {
		return "", errors.New("رد الأداة مش مفهوم")
	}
	var b strings.Builder
	for _, c := range r.Content {
		if c.Type == "text" {
			b.WriteString(c.Text)
			b.WriteString("\n")
		}
	}
	out := strings.TrimSpace(b.String())
	if r.IsError {
		if out == "" {
			out = "الأداة رجّعت خطأ"
		}
		return "", errors.New(out)
	}
	if out == "" {
		return "", errors.New("الأداة مرجّعتش نص")
	}
	return out, nil
}

// mcpRemoteCall runs tools/call on a vetted remote server (streamable HTTP, JSON or SSE).
func mcpRemoteCall(ctx context.Context, url, tool string, args map[string]any) (string, error) {
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://127.0.0.1") && !strings.HasPrefix(url, "http://localhost") {
		return "", errors.New("مصادر MCP البعيدة https بس")
	}
	session := ""
	call := func(method string, params any) (json.RawMessage, error) {
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
		req, _ := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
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
		if resp.StatusCode == 202 {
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
	}); err != nil {
		return "", err
	}
	call("notifications/initialized", nil) //nolint: best-effort
	res, err := call("tools/call", map[string]any{"name": tool, "arguments": args})
	if err != nil {
		return "", err
	}
	return mcpToolText(res)
}

// mcpStdioCall starts the local server, does the handshake, runs tools/call, and exits.
func mcpStdioCall(ctx context.Context, ref mcpToolRef, args map[string]any) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, mcpCallTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, mcpCommand(ref.Command), ref.Args...)
	e := os.Environ()
	for k, v := range ref.Env {
		e = append(e, k+"="+v)
	}
	cmd.Env = e
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return "", err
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
	readResp := func(wantID int) (json.RawMessage, error) {
		for {
			line, err := rd.ReadBytes('\n')
			if err != nil {
				return nil, errors.New("السيرفر قفل قبل ما يرد")
			}
			var msg struct {
				ID     *int            `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  json.RawMessage `json:"error"`
			}
			if json.Unmarshal(line, &msg) != nil || msg.ID == nil || *msg.ID != wantID {
				continue
			}
			if len(msg.Error) > 0 {
				return nil, errors.New("السيرفر رجّع خطأ")
			}
			return msg.Result, nil
		}
	}
	initID, err := send("initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "companyapp", "version": Version},
	})
	if err != nil {
		return "", err
	}
	if _, err := readResp(initID); err != nil {
		return "", err
	}
	nb, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	if _, err := stdin.Write(append(nb, '\n')); err != nil {
		return "", err
	}
	callID, err := send("tools/call", map[string]any{"name": ref.Tool, "arguments": args})
	if err != nil {
		return "", err
	}
	res, err := readResp(callID)
	if err != nil {
		return "", err
	}
	return mcpToolText(res)
}
