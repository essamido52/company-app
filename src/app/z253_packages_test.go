package app

// z253: في كل رن بنطبع قايمة الحزم اللي الموديول بيبنيها، مرتّبة. لما الشجرة بتاعتنا
// تختلف عن شجرة الناشر، الفرق بيبان في اللوج بدل ما نكتشفه لما حزمة عنده تتكسر.

import (
	"os/exec"
	"sort"
	"strings"
	"testing"
)

func TestZ253ModuleBuildsAndListsEveryPackage(t *testing.T) {
	goBin, ok := toolPath("go")
	if !ok {
		t.Fatal("go مش موجود: مش قادر أبني الموديول كله")
	}
	cmd := exec.Command(goBin, "list", "./...")
	cmd.Dir = ".." // جذر الموديول: كل حزمة، مش الحزمة دي بس
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list فشل: %v\n%s", err, string(out))
	}
	var pkgs []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			pkgs = append(pkgs, l)
		}
	}
	sort.Strings(pkgs)
	t.Logf("PACKAGES (%d):\n%s", len(pkgs), strings.Join(pkgs, "\n"))
	if len(pkgs) < 8 {
		t.Fatalf("عدد الحزم أقل من المتوقع: %d", len(pkgs))
	}
	bcmd := exec.Command(goBin, "build", "./...")
	bcmd.Dir = ".."
	build, err := bcmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build ./... فشل: %v\n%s", err, string(build))
	}
	vcmd := exec.Command(goBin, "vet", "./...")
	vcmd.Dir = ".."
	vet, err := vcmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go vet ./... فشل: %v\n%s", err, string(vet))
	}
}
