package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStreamD_Explain(t *testing.T) {
	g := sdTestGW(t)
	d := sdNewProject(t, g, "ex")
	sdWriteFile(t, d, "x.go", "package x\n\nfunc A() {}\n")
	out, err := sdExplainPrompt(d, "x.go")
	if err != nil {
		t.Fatal(err)
	}
	p := out["prompt"].(string)
	sdContains(t, p, "بالعربي", "x.go", "func A()")
	if out["language"] != "Go" || out["truncated"] != false {
		t.Fatalf("%v", out)
	}
	for _, bad := range []string{"../etc/passwd", "/etc/passwd", "", ".", "C:/x", "nope.go"} {
		if _, err := sdExplainPrompt(d, bad); err == nil {
			t.Fatalf("%q must be refused", bad)
		}
	}
	sdWriteFile(t, d, "big.txt", strings.Repeat("a", sdExplainMax+500))
	out, _ = sdExplainPrompt(d, "big.txt")
	if out["truncated"] != true {
		t.Fatal("truncation flag")
	}
	sdWriteFile(t, d, "bin.dat", "a\x00b")
	if _, err := sdExplainPrompt(d, "bin.dat"); err == nil {
		t.Fatal("binary refused")
	}
	// symlink escaping the project
	outside := filepath.Join(t.TempDir(), "secret.txt")
	os.WriteFile(outside, []byte("top"), 0o644)
	if os.Symlink(outside, filepath.Join(d, "link.txt")) == nil {
		if _, err := sdExplainPrompt(d, "link.txt"); err == nil {
			t.Fatal("symlink out of project must be refused")
		}
	}
}
