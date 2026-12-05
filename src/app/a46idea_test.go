package app

// 46: the hint list compares the project's own description of itself (the bullets of
// README.md and SPEC.md) with the code, so a feature that was written down and never
// built is named with the words the project used for it.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestForgottenHintsNameFeaturesTheProjectPromisedAndNeverBuilt(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "README.md"), []byte("# Shop\n\n- export orders to PDF\n- send an invoice by email\n- print a receipt\n"), 0o644)
	os.WriteFile(filepath.Join(d, "main.go"), []byte("package main\n\nfunc main() { sendInvoice() }\n"), 0o644)
	for _, f := range []string{".gitignore", "SPEC.md", "main_test.go"} {
		os.WriteFile(filepath.Join(d, f), []byte("x"), 0o644)
	}
	var hint string
	for _, it := range forgottenInProject(d) {
		if it.ID == "idea" {
			hint = it.Why
		}
	}
	if hint == "" {
		t.Fatal("46: the README promises PDF export and a receipt and neither is in the code, the hint must name them")
	}
	for _, want := range []string{"export", "pdf", "receipt"} {
		if !strings.Contains(hint, want) {
			t.Errorf("46: %q is promised in the README and absent from the code, it must be named: %s", want, hint)
		}
	}
	if strings.Contains(hint, "invoice") {
		t.Errorf("46: the invoice is in the code, it must not be reported as missing: %s", hint)
	}

	// build what was promised: the hint goes away
	os.WriteFile(filepath.Join(d, "main.go"), []byte("package main\n\nfunc main() { sendInvoice(); exportPDF(); printReceipt() }\n"), 0o644)
	for _, it := range forgottenInProject(d) {
		if it.ID == "idea" {
			t.Fatalf("46: every promised feature is in the code now, the hint must go away: %s", it.Why)
		}
	}
}

func TestForgottenIdeaStaysQuietOnArabicOnlyBullets(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "README.md"), []byte("# مشروع\n\n- بيصدّر الطلبات\n- بيطبع الفاتورة\n"), 0o644)
	os.WriteFile(filepath.Join(d, "main.go"), []byte("package main\n"), 0o644)
	for _, it := range forgottenInProject(d) {
		if it.ID == "idea" {
			t.Fatalf("46: Arabic-only bullets must not be reported as missing code: %s", it.Why)
		}
	}
}
