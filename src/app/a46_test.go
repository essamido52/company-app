package app

// 46: the "what you may have forgotten" list also reads the declared dependencies and
// points out the ones the code never uses. It is a hint from the project's own files,
// no model call and no request spent, and it stays quiet when everything is used.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestForgottenHintsFindUnusedDeclaredDependencies(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "package.json"), []byte(`{"dependencies":{"express":"^4","lodash":"^4"},"devDependencies":{"jest":"^29"}}`), 0o644)
	os.WriteFile(filepath.Join(d, "requirements.txt"), []byte("requests==2.31.0\nflask>=3\n# comment\n-r base.txt\n"), 0o644)
	os.WriteFile(filepath.Join(d, "app.js"), []byte("const express = require('express');\napp.listen(3000);\n"), 0o644)
	os.WriteFile(filepath.Join(d, "main.py"), []byte("import requests\nprint(requests.get('x'))\n"), 0o644)
	for _, f := range []string{"README.md", ".gitignore", "SPEC.md", "app.test.js", "test_main.py"} {
		os.WriteFile(filepath.Join(d, f), []byte("x"), 0o644)
	}

	var hint string
	for _, it := range forgottenInProject(d) {
		if it.ID == "unuseddep" {
			hint = it.Why
		}
	}
	if hint == "" {
		t.Fatal("46: the unused declared dependencies must be reported")
	}
	for _, want := range []string{"lodash", "flask", "jest"} {
		if !strings.Contains(hint, want) {
			t.Errorf("46: %s is declared and never used, it must be named: %s", want, hint)
		}
	}
	for _, no := range []string{"express", "requests"} {
		if strings.Contains(hint, no) {
			t.Errorf("46: %s is used in the code and must not be reported: %s", no, hint)
		}
	}

	// everything used: the hint goes away
	os.WriteFile(filepath.Join(d, "app.js"), []byte("const express=require('express');const lodash=require('lodash');const jest=require('jest');\n"), 0o644)
	os.WriteFile(filepath.Join(d, "main.py"), []byte("import requests\nimport flask\n"), 0o644)
	for _, it := range forgottenInProject(d) {
		if it.ID == "unuseddep" {
			t.Fatalf("46: nothing is unused now, the hint must go away: %s", it.Why)
		}
	}
}

func TestForgottenHintsStayQuietWithoutADependencyFile(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "main.go"), []byte("package main\n"), 0o644)
	for _, it := range forgottenInProject(d) {
		if it.ID == "unuseddep" {
			t.Fatalf("46: no dependency file means no unused-dependency hint: %+v", it)
		}
	}
}
