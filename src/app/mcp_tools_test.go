package app

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseToolRequests(t *testing.T) {
	out := "شوية كلام\n<<TOOL: Docs/search>>\n{\"q\":\"add numbers\"}\n<<END>>\nكلام تاني\n<<TOOL: Docs/read>>\n<<END>>\n"
	clean, reqs := parseToolRequests(out)
	if len(reqs) != 2 {
		t.Fatalf("reqs %+v", reqs)
	}
	if reqs[0].Server != "Docs" || reqs[0].Tool != "search" || reqs[0].Args != `{"q":"add numbers"}` {
		t.Fatalf("req0 %+v", reqs[0])
	}
	if reqs[1].Args != "{}" {
		t.Fatalf("empty args must become {}: %+v", reqs[1])
	}
	if strings.Contains(clean, "<<TOOL") || !strings.Contains(clean, "شوية كلام") || !strings.Contains(clean, "كلام تاني") {
		t.Fatalf("clean %q", clean)
	}
	// a marker with broken JSON stays in the text and makes no request
	_, reqs = parseToolRequests("<<TOOL: A/b>>\n{oops}\n<<END>>\n")
	if len(reqs) != 0 {
		t.Fatalf("broken JSON must be ignored: %+v", reqs)
	}
}

// fakeToolMCP answers the streamable-HTTP handshake plus tools/call with text content.
func fakeToolMCP(t *testing.T, sse bool, answer string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		json.NewDecoder(r.Body).Decode(&m)
		method, _ := m["method"].(string)
		if strings.HasPrefix(method, "notifications/") {
			w.WriteHeader(202)
			return
		}
		w.Header().Set("Mcp-Session-Id", "sess-1")
		var result any
		switch method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{}}
		case "tools/list":
			result = map[string]any{"tools": []mcpTool{{Name: "search", Desc: "بحث في التوثيق"}}}
		case "tools/call":
			params, _ := m["params"].(map[string]any)
			if params["name"] != "search" {
				b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "error": map[string]any{"code": -32601, "message": "unknown tool"}})
				w.Header().Set("Content-Type", "application/json")
				w.Write(b)
				return
			}
			result = map[string]any{"content": []map[string]string{{"type": "text", "text": answer}}}
		default:
			result = map[string]any{}
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "result": result})
		if sse {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "event: message\ndata: %s\n\n", b)
		} else {
			w.Header().Set("Content-Type", "application/json")
			w.Write(b)
		}
	}))
}

func TestMCPRemoteCallToolJSONAndSSE(t *testing.T) {
	for _, sse := range []bool{false, true} {
		srv := fakeToolMCP(t, sse, "الإجابة من التوثيق")
		old := scoutHTTPClient
		scoutHTTPClient = srv.Client()
		res, err := mcpRemoteCall(context.Background(), srv.URL, "search", map[string]any{"q": "x"})
		scoutHTTPClient = old
		srv.Close()
		if err != nil {
			t.Fatalf("sse=%v: %v", sse, err)
		}
		if res != "الإجابة من التوثيق" {
			t.Fatalf("sse=%v: %q", sse, res)
		}
	}
}

func TestMCPRemoteCallUnknownToolRefused(t *testing.T) {
	srv := fakeToolMCP(t, false, "x")
	defer srv.Close()
	old := scoutHTTPClient
	scoutHTTPClient = srv.Client()
	defer func() { scoutHTTPClient = old }()
	if _, err := mcpRemoteCall(context.Background(), srv.URL, "delete-everything", map[string]any{}); err == nil {
		t.Fatal("unknown tool must be refused")
	}
}

// TestMCPHelperProcess is not a test: it is a tiny stdio MCP server the tests spawn.
func TestMCPHelperProcess(t *testing.T) {
	if os.Getenv("GO_MCP_HELPER") != "1" {
		return
	}
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var m map[string]any
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		method, _ := m["method"].(string)
		id, hasID := m["id"]
		if !hasID || strings.HasPrefix(method, "notifications/") {
			continue
		}
		var result any
		switch method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{}}
		case "tools/list":
			result = map[string]any{"tools": []mcpTool{{Name: "search", Desc: "بحث"}}}
		case "tools/call":
			params, _ := m["params"].(map[string]any)
			args, _ := params["arguments"].(map[string]any)
			result = map[string]any{"content": []map[string]string{{"type": "text", "text": "STDIO-ANSWER " + fmt.Sprint(args["q"])}}}
		default:
			result = map[string]any{}
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
		fmt.Println(string(b))
	}
	os.Exit(0)
}

func TestMCPStdioCallTool(t *testing.T) {
	ref := mcpToolRef{
		Server:  "local",
		Tool:    "search",
		Command: os.Args[0],
		Args:    []string{"-test.run=TestMCPHelperProcess"},
		Env:     map[string]string{"GO_MCP_HELPER": "1"},
	}
	g := testGW(t)
	res, err := g.mcpCallTool(context.Background(), ref, `{"q":"سؤال"}`)
	if err != nil {
		t.Fatal(err)
	}
	if res != "STDIO-ANSWER سؤال" {
		t.Fatalf("%q", res)
	}
	g.mcp.mu.Lock()
	calls, last, ok := g.mcp.Calls, g.mcp.LastCall, g.mcp.LastOK
	g.mcp.mu.Unlock()
	if calls != 1 || last != "local/search" || !ok {
		t.Fatalf("stats calls=%d last=%s ok=%v", calls, last, ok)
	}
}

func TestFindToolRefusesUnknownServers(t *testing.T) {
	g := testGW(t)
	if _, ok := g.findTool("evil", "run"); ok {
		t.Fatal("unknown server must not resolve")
	}
	if g.mcpToolsPrompt() != "" {
		t.Fatal("no tools means no prompt section: the builder flow stays untouched")
	}
}

// TestEngineUsesMCPToolWhileBuilding: the builder asks for docs first, the engine
// runs the call against the vetted server, feeds the answer back, and the final
// files pass all the gates. The whole thing shows up in events and /api/ops.
func TestEngineUsesMCPToolWhileBuilding(t *testing.T) {
	srv := fakeToolMCP(t, false, "معلومة من التوثيق: استخدم strconv")
	defer srv.Close()
	old := scoutHTTPClient
	scoutHTTPClient = srv.Client()
	defer func() { scoutHTTPClient = old }()

	var toolAsked, finalBuild int32
	llm := func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		sys := msgs[0].Content
		switch {
		case strings.Contains(sys, "فريق استقبال"):
			return "فهمت. المقاسات؟", "m1", nil
		case strings.Contains(sys, "مواصفات مكتوبة"):
			return "# مواصفات\nدالة Add تجمع رقمين.", "m1", nil
		case strings.Contains(sys, "خطة تنفيذ"):
			return "# المرحلة 1\n## خطوة 1\n1. دالة Add في calc.go مع اختبار: Add(2,3)=5\n", "m1", nil
		case strings.Contains(sys, "مراجع مستقل"):
			return "VERDICT: PASS", "m2", nil
		default:
			user := msgs[1].Content
			if !strings.Contains(user, "<<TOOL:") {
				t.Errorf("builder prompt has no tools section")
			}
			if strings.Contains(user, "نتايجها") {
				if !strings.Contains(user, "معلومة من التوثيق") {
					t.Errorf("tool answer not fed back")
				}
				atomic.AddInt32(&finalBuild, 1)
				return goodCode, "m1", nil
			}
			atomic.AddInt32(&toolAsked, 1)
			return "<<TOOL: Docs/search>>\n{\"q\":\"strconv example\"}\n<<END>>\n", "m1", nil
		}
	}
	g, e := engGW(t, llm)
	// the vetted remote add-on as the scout would have discovered it
	g.scout.mu.Lock()
	g.scout.Remote = []mcpServer{{Name: "Docs", Command: srv.URL, Source: "بعيد (موثوق)", Tools: []mcpTool{{Name: "search", Desc: "بحث في التوثيق"}}}}
	g.scout.mu.Unlock()

	setupProject(t, g, "calc")
	call(g, "/api/spec/approve", map[string]string{"project": "calc"})
	if w := call(g, "/api/plan/generate", map[string]string{"project": "calc"}); w.Code != 200 {
		t.Fatalf("plan %d %s", w.Code, w.Body)
	}
	if err := e.Start("calc"); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, "calc", "done", "blocked")
	if s := e.State("calc"); s.Status != "done" {
		evs, _ := e.Events("calc", 0, 100)
		for _, ev := range evs {
			t.Log(ev.Kind, ev.Role, ev.Text)
		}
		t.Fatalf("state %+v", s)
	}
	if toolAsked == 0 || finalBuild == 0 {
		t.Fatalf("toolAsked=%d finalBuild=%d", toolAsked, finalBuild)
	}
	g.mcp.mu.Lock()
	calls, last, ok := g.mcp.Calls, g.mcp.LastCall, g.mcp.LastOK
	g.mcp.mu.Unlock()
	if calls == 0 || last != "Docs/search" || !ok {
		t.Fatalf("stats calls=%d last=%s ok=%v", calls, last, ok)
	}
	evs, _ := e.Events("calc", 0, 200)
	sawTool := false
	for _, ev := range evs {
		if ev.Kind == "tool" {
			sawTool = true
		}
	}
	if !sawTool {
		t.Fatal("no tool event in the project feed")
	}
	// the ops card shows the engine use
	var found bool
	for _, op := range g.opsSnapshot() {
		if op.ID == "mcp" && strings.Contains(op.Detail, "استخدمها المهندسين") {
			found = true
		}
	}
	if !found {
		t.Fatal("ops card does not show engine MCP use")
	}
}

func TestMCPCallTimeoutDoesNotHang(t *testing.T) {
	// a stdio server that never answers must fail inside the timeout, not hang the build
	ref := mcpToolRef{
		Server:  "local",
		Tool:    "search",
		Command: os.Args[0],
		Args:    []string{"-test.run=TestMCPSilentHelper"},
		Env:     map[string]string{"GO_MCP_HELPER": "silent"},
	}
	g := testGW(t)
	start := time.Now()
	_, err := g.mcpCallTool(context.Background(), ref, "{}")
	if err == nil {
		t.Fatal("a silent server must error")
	}
	if time.Since(start) > mcpCallTimeout+5*time.Second {
		t.Fatalf("took %v", time.Since(start))
	}
}

// TestMCPSilentHelper reads stdin and never answers.
func TestMCPSilentHelper(t *testing.T) {
	if os.Getenv("GO_MCP_HELPER") != "silent" {
		return
	}
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
	}
	os.Exit(0)
}
