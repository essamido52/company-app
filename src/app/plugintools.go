package app

// C12: tools the user adds himself in data/tools/*.json (name, description,
// command). They are shown to the model as allowed tools, and any command that
// smells like a dangerous shell is refused before it can run.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type scPluginTool struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Command     string   `json:"command"`
	Args        []string `json:"args"`
	Enabled     bool     `json:"enabled"`
	Source      string   `json:"source,omitempty"`
}

var scToolNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)

// scShellInterpreters are refused as plugin commands: they turn a fixed command
// into "run whatever string you were given".
var scShellInterpreters = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "fish": true, "cmd": true, "cmd.exe": true,
	"powershell": true, "powershell.exe": true, "pwsh": true, "pwsh.exe": true,
	"wsl": true, "wsl.exe": true, "python -c": true,
}

// scValidatePluginTool checks one tool definition.
func scValidatePluginTool(t scPluginTool) error {
	if !scToolNameRe.MatchString(t.Name) {
		return errors.New("اسم الأداة لازم حروف إنجليزي صغيرة وأرقام و _ (من 2 لـ 32 حرف): " + t.Name)
	}
	cmd := strings.TrimSpace(t.Command)
	if cmd == "" {
		return errors.New("الأداة " + t.Name + " من غير أمر")
	}
	if strings.ContainsAny(cmd, `/\`) {
		return errors.New("أمر الأداة لازم اسم برنامج بسيط، مش مسار: " + cmd)
	}
	if scShellInterpreters[strings.ToLower(cmd)] {
		return errors.New("الأداة " + t.Name + " بتستخدم shell (" + cmd + ")، وده مرفوض. اكتب الأمر الحقيقي مباشرة.")
	}
	if scHasShellMeta(cmd) {
		return errors.New("أمر الأداة فيه رموز shell مرفوضة: " + cmd)
	}
	for _, a := range t.Args {
		if scHasShellMeta(a) {
			return errors.New("الأداة " + t.Name + " فيها وسيط برموز shell مرفوضة: " + a)
		}
	}
	return nil
}

// scLoadPluginTools reads every data/tools/*.json. A broken file is skipped and
// reported, never fatal.
func scLoadPluginTools(dataDir string) ([]scPluginTool, []string) {
	dir := filepath.Join(dataDir, "tools")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil
	}
	var out []scPluginTool
	var problems []string
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			continue
		}
		var t scPluginTool
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			problems = append(problems, e.Name()+": مقروش")
			continue
		}
		if err := json.Unmarshal(b, &t); err != nil {
			problems = append(problems, e.Name()+": JSON غلط")
			continue
		}
		if err := scValidatePluginTool(t); err != nil {
			problems = append(problems, e.Name()+": "+err.Error())
			continue
		}
		t.Source = e.Name()
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, problems
}

// scPluginToolsPrompt is the block the model sees in its instructions.
func scPluginToolsPrompt(tools []scPluginTool) string {
	var enabled []scPluginTool
	for _, t := range tools {
		if t.Enabled {
			enabled = append(enabled, t)
		}
	}
	if len(enabled) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("أدوات المستخدم المتاحة (plugin tools):\n")
	for _, t := range enabled {
		sb.WriteString("- " + t.Name + ": " + t.Description + "\n")
	}
	sb.WriteString("لازم تقول اسم الأداة بالظبط زي ما هو مكتوب.")
	return sb.String()
}

type scPluginRunResult struct {
	OK     bool   `json:"ok"`
	Tool   string `json:"tool"`
	Exit   int    `json:"exit"`
	Output string `json:"output"`
	Ms     int64  `json:"ms"`
	Hint   string `json:"hint,omitempty"`
}

// scRunPluginTool executes one enabled tool with a hard timeout and no shell.
func scRunPluginTool(ctx context.Context, t scPluginTool, extra []string, timeout time.Duration) scPluginRunResult {
	if !t.Enabled {
		return scPluginRunResult{Tool: t.Name, Hint: "الأداة " + t.Name + " متوقفة. شغلها من ملفها في data/tools."}
	}
	if err := scValidatePluginTool(t); err != nil {
		return scPluginRunResult{Tool: t.Name, Hint: err.Error()}
	}
	args := append(append([]string(nil), t.Args...), extra...)
	for _, a := range args {
		if scHasShellMeta(a) {
			return scPluginRunResult{Tool: t.Name, Hint: "وسيط فيه رموز shell مرفوضة: " + a}
		}
	}
	if _, err := exec.LookPath(t.Command); err != nil {
		return scPluginRunResult{Tool: t.Name, Hint: "الأمر " + t.Command + " مش متسطب على الجهاز."}
	}
	if timeout <= 0 || timeout > 2*time.Minute {
		timeout = 30 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := hiddenCommandContext(runCtx, t.Command, args...)
	hideWindow(cmd)
	start := time.Now()
	out, err := cmd.CombinedOutput()
	exit := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			exit = ee.ExitCode()
		} else {
			exit = -1
		}
	}
	text := string(out)
	r := []rune(text)
	if len(r) > 4000 {
		text = string(r[:4000]) + "\n... (مختصر)"
	}
	return scPluginRunResult{OK: exit == 0, Tool: t.Name, Exit: exit, Output: text, Ms: time.Since(start).Milliseconds()}
}

func (g *Gateway) handlePluginTools(w http.ResponseWriter, r *http.Request) {
	tools, problems := scLoadPluginTools(g.P.Data())
	out := map[string]any{"count": len(tools), "tools": tools, "problems": problems, "dir": filepath.Join(g.P.Data(), "tools")}
	if len(tools) == 0 {
		out["hint"] = "مفيش أدوات من المستخدم لسه. ضيف ملف JSON في data/tools فيه name و description و command و enabled."
	}
	jsonOut(w, out)
}

func (g *Gateway) handlePluginToolRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	var in struct {
		Name string   `json:"name"`
		Args []string `json:"args"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	tools, _ := scLoadPluginTools(g.P.Data())
	for _, t := range tools {
		if t.Name == in.Name {
			jsonOut(w, scRunPluginTool(r.Context(), t, in.Args, 30*time.Second))
			return
		}
	}
	writeErr(w, 400, "مفيش أداة بالاسم ده: "+in.Name)
}
