package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStreamCPluginToolsLoadAndValidate(t *testing.T) {
	g := testGW(t)
	dir := filepath.Join(g.P.Data(), "tools")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	good := `{"name":"go_version","description":"يطبع نسخة Go","command":"go","args":["version"],"enabled":true}`
	bad := `{"name":"shell_tool","description":"خطر","command":"sh","args":["-c","whoami"],"enabled":true}`
	if err := os.WriteFile(filepath.Join(dir, "good.json"), []byte(good), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.json"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	tools, problems := scLoadPluginTools(g.P.Data())
	if len(tools) != 1 || tools[0].Name != "go_version" {
		t.Fatalf("tools = %+v", tools)
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "shell") {
		t.Fatalf("problems = %v", problems)
	}
	prompt := scPluginToolsPrompt(tools)
	if !strings.Contains(prompt, "go_version") {
		t.Fatalf("prompt = %q", prompt)
	}
	if strings.Contains(prompt, "shell_tool") {
		t.Fatal("a refused tool must not reach the model")
	}
}

func TestStreamCPluginToolRun(t *testing.T) {
	tool := scPluginTool{Name: "go_version", Command: "go", Args: []string{"version"}, Enabled: true}
	res := scRunPluginTool(context.Background(), tool, nil, 20*time.Second)
	if !res.OK || !strings.Contains(res.Output, "go version go") {
		t.Fatalf("run = %+v", res)
	}
	off := tool
	off.Enabled = false
	res = scRunPluginTool(context.Background(), off, nil, time.Second)
	if res.OK || res.Hint == "" {
		t.Fatalf("disabled tool should give a neutral hint: %+v", res)
	}
}

func TestStreamCPluginToolDangerousArgs(t *testing.T) {
	if err := scValidatePluginTool(scPluginTool{Name: "ok", Command: "go", Args: []string{"test; rm -rf /"}}); err == nil {
		t.Fatal("an argument with a shell separator must be refused")
	}
	if err := scValidatePluginTool(scPluginTool{Name: "ok", Command: "powershell"}); err == nil {
		t.Fatal("powershell must be refused as a plugin command")
	}
	if err := scValidatePluginTool(scPluginTool{Name: "BAD NAME", Command: "go"}); err == nil {
		t.Fatal("a bad tool name must be refused")
	}
}
