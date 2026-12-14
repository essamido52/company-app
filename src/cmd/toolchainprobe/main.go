// toolchainprobe proves on a real machine that the app installs its own Go when the
// machine has none, checks the official sha256, and that the installed copy really
// builds and tests a project. It is a harness: it changes nothing in the product.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"companyapp/app"
)

func main() {
	fail := 0
	say := func(ok bool, format string, a ...any) {
		line := fmt.Sprintf(format, a...)
		if ok {
			fmt.Println("OK   " + line)
			return
		}
		fmt.Println("FAIL " + line)
		fail++
	}

	if p, err := exec.LookPath("go"); err == nil {
		say(false, "go must not be on PATH before the install, found %s", p)
	} else {
		say(true, "go is not on PATH before the install")
	}

	root, err := os.MkdirTemp("", "zx-probe-")
	if err != nil {
		fmt.Println("FAIL temp dir: " + err.Error())
		os.Exit(2)
	}
	defer os.RemoveAll(root)
	app.SetToolsRoot(root) // z252: المجلد بقى atomic.Value بيتظبط مرة واحدة

	gobin, err := app.InstallGo(app.ToolsRootNow(), func(s string) { fmt.Println("  install: " + s) })
	say(err == nil, "InstallGo returned a binary: %q err=%v", gobin, err)
	if err != nil {
		fmt.Println("RESULT: the app could not install Go")
		os.Exit(1)
	}
	say(strings.HasPrefix(strings.ToLower(gobin), strings.ToLower(app.ToolsRootNow())),
		"the binary the gates will run lives in the program's own folder: %s", gobin)

	out, err := exec.Command(gobin, "version").CombinedOutput()
	say(err == nil, "%s version -> %s", filepath.Base(gobin), strings.TrimSpace(string(out)))

	proj := filepath.Join(root, "demo")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		fmt.Println("FAIL project dir: " + err.Error())
		os.Exit(2)
	}
	os.WriteFile(filepath.Join(proj, "go.mod"), []byte("module demo\n\ngo 1.22\n"), 0o644)
	os.WriteFile(filepath.Join(proj, "main.go"),
		[]byte("package main\n\nfunc Add(a, b int) int { return a + b }\n\nfunc main() { _ = Add(1, 2) }\n"), 0o644)
	os.WriteFile(filepath.Join(proj, "main_test.go"),
		[]byte("package main\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(1, 2) != 3 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n"), 0o644)

	run := func(args ...string) (string, error) {
		c := exec.Command(gobin, args...)
		c.Dir = proj
		b, e := c.CombinedOutput()
		return strings.TrimSpace(string(b)), e
	}
	bo, berr := run("build", "./...")
	say(berr == nil, "go build ./... with the installed go: err=%v out=%q", berr, bo)
	to, terr := run("test", "./...")
	say(terr == nil, "go test ./... with the installed go: err=%v out=%q", terr, to)

	if _, err := exec.LookPath("go"); err == nil {
		say(false, "go must still be off PATH after the install (the app uses its own copy)")
	} else {
		say(true, "PATH still has no go: the gates can only have used the installed copy")
	}

	if fail > 0 {
		fmt.Printf("RESULT: %d check(s) failed\n", fail)
		os.Exit(1)
	}
	fmt.Println("RESULT: every check passed")
}
