package app

// C5: run one project command and keep everything it printed as a log file for
// review. The command comes from the app (a fixed, allowlisted program), never
// from model text, and no shell is involved: arguments go straight to the process.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// scRunAllow is the set of programs a project command may use.
var scRunAllow = map[string]bool{
	"go": true, "node": true, "npm": true, "npx": true,
	"python": true, "python3": true, "pytest": true,
	"make": true, "git": true, "cargo": true, "dotnet": true,
}

// scShellMeta are the characters that would let one argument become several
// commands. They are refused everywhere, so nothing can chain a second command.
var scShellMeta = []string{";", "&&", "||", "|", "`", "$(", ">", "<", "\n", "\r", "&"}

func scHasShellMeta(s string) bool {
	for _, m := range scShellMeta {
		if strings.Contains(s, m) {
			return true
		}
	}
	return false
}

// scCheckCommand validates the program and every argument.
func scCheckCommand(name string, args []string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("مفيش أمر يتنفذ")
	}
	if strings.ContainsAny(name, `/\`) {
		return errors.New("الأمر لازم يكون اسم برنامج بسيط زي go أو npm، مش مسار")
	}
	if !scRunAllow[name] {
		return errors.New("الأمر " + name + " مش مسموح. المسموح: go, node, npm, npx, python, python3, pytest, make, git, cargo, dotnet")
	}
	for _, a := range args {
		if scHasShellMeta(a) {
			return errors.New("الوسيط فيه رموز shell مرفوضة: " + a)
		}
	}
	return nil
}

type scRunLogResult struct {
	OK      bool   `json:"ok"`
	LogPath string `json:"log_path,omitempty"`
	Exit    int    `json:"exit"`
	Message string `json:"message"`
	Tail    string `json:"tail,omitempty"`
}

// scRunLogged runs the command in dir and writes stdout and stderr into one log file.
func scRunLogged(ctx context.Context, dir, logDir string, timeout time.Duration, name string, args []string) (scRunLogResult, error) {
	if err := scCheckCommand(name, args); err != nil {
		return scRunLogResult{}, err
	}
	if _, err := exec.LookPath(name); err != nil {
		return scRunLogResult{OK: true, Exit: -1, Message: name + " مش متسطب على الجهاز، فمفيش حاجة اتنفذت."}, nil
	}
	if timeout <= 0 || timeout > 10*time.Minute {
		timeout = 2 * time.Minute
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := hiddenCommandContext(runCtx, name, args...)
	cmd.Dir = dir
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	start := time.Now()
	err := cmd.Run()
	el := time.Since(start)
	exit := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			exit = ee.ExitCode()
		} else {
			exit = -1
		}
	}
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return scRunLogResult{}, err
	}
	stamp := start.Format("20060102-150405")
	path := filepath.Join(logDir, fmt.Sprintf("run-%s-%s.log", stamp, strings.ReplaceAll(name, string(filepath.Separator), "_")))
	var sb strings.Builder
	fmt.Fprintf(&sb, "# run %s\n", start.Format(time.RFC3339))
	fmt.Fprintf(&sb, "# dir: %s\n", dir)
	fmt.Fprintf(&sb, "# command: %s %s\n", name, strings.Join(args, " "))
	fmt.Fprintf(&sb, "# exit: %d\n", exit)
	fmt.Fprintf(&sb, "# duration: %s\n", el.Round(time.Millisecond))
	sb.WriteString("# ---- stdout ----\n")
	sb.Write(out.Bytes())
	sb.WriteString("\n# ---- stderr ----\n")
	sb.Write(errb.Bytes())
	if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		return scRunLogResult{}, err
	}
	tail := out.String() + errb.String()
	r := []rune(tail)
	if len(r) > 600 {
		tail = "..." + string(r[len(r)-600:])
	}
	msg := fmt.Sprintf("الأمر خلص بكود %d في %s، واللوج محفوظ", exit, el.Round(time.Millisecond))
	if exit == 0 {
		msg = fmt.Sprintf("الأمر نجح في %s، واللوج محفوظ", el.Round(time.Millisecond))
	}
	return scRunLogResult{OK: exit == 0, LogPath: path, Exit: exit, Message: msg, Tail: tail}, nil
}

func (g *Gateway) handleRunLog(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	var in struct {
		Project    string   `json:"project"`
		Command    string   `json:"command"`
		Args       []string `json:"args"`
		TimeoutSec int      `json:"timeout_sec"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	dir, err := scProjectDir(g, in.Project)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	res, err := scRunLogged(r.Context(), dir, g.P.Logs(), time.Duration(in.TimeoutSec)*time.Second, in.Command, in.Args)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	jsonOut(w, res)
}

func (g *Gateway) handleRunLogs(w http.ResponseWriter, r *http.Request) {
	ents, err := os.ReadDir(g.P.Logs())
	if err != nil {
		jsonOut(w, map[string]any{"count": 0, "logs": []any{}, "hint": "مفيش لوجات تشغيل لسه."})
		return
	}
	limit := 20
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 200 {
		limit = v
	}
	type row struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
		At   string `json:"at"`
	}
	var rows []row
	for i := len(ents) - 1; i >= 0 && len(rows) < limit; i-- {
		e := ents[i]
		if e.IsDir() || !strings.HasPrefix(e.Name(), "run-") || !strings.HasSuffix(e.Name(), ".log") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		rows = append(rows, row{Name: e.Name(), Size: info.Size(), At: info.ModTime().Format("2006-01-02 15:04")})
	}
	out := map[string]any{"count": len(rows), "logs": rows, "dir": g.P.Logs()}
	if len(rows) == 0 {
		out["hint"] = "مفيش لوجات تشغيل لسه. شغل أمر من المشروع وهيتحفظ هنا."
	}
	jsonOut(w, out)
}
