package app

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The fake MCP server lives inside the test binary: the parent test re-executes itself
// with MCP_FAKE=1, and the child answers initialize + tools/list on stdin/stdout.
func TestMCPFakeServer(t *testing.T) {
	if os.Getenv("MCP_FAKE") != "1" {
		t.Skip("ENV-SKIP: child process mode")
	}
	mcpFakeMain()
}

func mcpFakeMain() {
	rd := bufio.NewReader(os.Stdin)
	for {
		line, err := rd.ReadBytes('\n')
		if err != nil {
			return
		}
		var msg struct {
			ID     *int   `json:"id"`
			Method string `json:"method"`
		}
		if json.Unmarshal(line, &msg) != nil || msg.ID == nil {
			continue // notification
		}
		var result any
		switch msg.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{}}
		case "tools/list":
			result = map[string]any{"tools": []mcpTool{{Name: "read_file", Desc: "reads a file"}, {Name: "write_file"}}}
		default:
			result = map[string]any{}
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": *msg.ID, "result": result})
		fmt.Println(string(b))
	}
}

func TestMCPQueryEndToEnd(t *testing.T) {
	tools, err := mcpQuery(os.Args[0], []string{"-test.run=^TestMCPFakeServer$"}, map[string]string{"MCP_FAKE": "1"}, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 2 || tools[0].Name != "read_file" || tools[0].Desc == "" {
		t.Fatalf("%+v", tools)
	}
}

func TestMCPQueryDeadCommand(t *testing.T) {
	if _, err := mcpQuery("no-such-command-xyz", nil, nil, 5*time.Second); err == nil {
		t.Fatal("a dead command must error, not hang")
	}
}

// Discovery reads our own config/mcp.json and queries the servers it declares.
func TestMCPDiscoveryFromOwnConfig(t *testing.T) {
	g := testGW(t)
	os.MkdirAll(g.P.Config(), 0o755)
	cfg := fmt.Sprintf(`{"mcpServers":{"files":{"command":%q,"args":["-test.run=^TestMCPFakeServer$"],"env":{"MCP_FAKE":"1"}},"broken":{"command":"no-such-command-xyz"}}}`, os.Args[0])
	os.WriteFile(filepath.Join(g.P.Config(), "mcp.json"), []byte(cfg), 0o644)
	// a server runs only after the owner turns it on, even one from our own config
	g.mcpRecordConsent("files", os.Args[0], []string{"-test.run=^TestMCPFakeServer$"}, true)
	g.mcpRecordConsent("broken", "no-such-command-xyz", nil, true)
	g.mcpRefresh()
	g.mcp.mu.Lock()
	servers := g.mcp.Servers
	g.mcp.mu.Unlock()
	if len(servers) != 2 {
		t.Fatalf("%+v", servers)
	}
	byName := map[string]mcpServer{}
	for _, s := range servers {
		byName[s.Name] = s
	}
	if len(byName["files"].Tools) != 2 || byName["files"].Error != "" {
		t.Fatalf("files server: %+v", byName["files"])
	}
	if byName["broken"].Error == "" {
		t.Fatal("broken server must show its error")
	}
	if byName["files"].Source != "mcp.json" {
		t.Fatalf("source = %q", byName["files"].Source)
	}
}

// TestMCPConfigDiscoveryFindsUnnamedTools locks generic discovery: a config from a tool we
// never named must be found purely because it declares mcpServers.
func TestMCPConfigDiscoveryFindsUnnamedTools(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", home)
	}
	deep := filepath.Join(home, ".some-new-tool", "settings")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	good := `{"mcpServers":{"brand-new-server":{"command":"srv","args":["--stdio"]}},"other":true}`
	if err := os.WriteFile(filepath.Join(deep, "config.json"), []byte(good), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deep, "plain.json"), []byte(`{"no":"servers"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	found := mcpConfigPathsDiscovered()
	var hit, plain bool
	for _, p := range found {
		if strings.HasSuffix(p, "config.json") {
			hit = true
		}
		if strings.HasSuffix(p, "plain.json") {
			plain = true
		}
	}
	if !hit {
		t.Fatalf("unnamed tool config with mcpServers not discovered: %v", found)
	}
	if plain {
		t.Fatal("a json without mcpServers must not be picked up")
	}
}
