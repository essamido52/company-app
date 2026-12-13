package app

// 212: نقطة التأسيس مابتدخلش الموديل خالص.
//
// pyproject.toml وpackage.json وgo.mod و.gitignore وهيكل مجلد التستات حاجات
// معروفة: شكلها ثابت ومكتوب في وثائق اللغة نفسها. قبل كده البرنامج كان بيسأل
// الموديل عنها، فالنقطة كانت تاخد لحد 5 محاولات (نداء لكل محاولة + نداء مراجعة)
// وكمان تفشل لأن التستات لسه مش موجودة. دلوقتي البرنامج بيكتبها من قالب،
// والفحوصات هي اللي بتحكم: لو القالب ماكفاش، الشغل العادي (بالموديل) هو اللي
// يكمّل — مفيش تسامح ومفيش قبول من غير فحص.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// scaffoldStackOf: النوع من نص النقطة نفسها، مش تخمين.
func scaffoldStackOf(itemText string) string {
	t := strings.ToLower(itemText)
	switch {
	case strings.Contains(t, "pyproject"), strings.Contains(t, "setup.py"),
		strings.Contains(t, "python"), strings.Contains(t, "numpy"), strings.Contains(t, "pytest"):
		return "python"
	case strings.Contains(t, "package.json"), strings.Contains(t, "node"), strings.Contains(t, "npm"):
		return "node"
	case strings.Contains(t, "go.mod"), strings.Contains(t, "golang"):
		return "go"
	}
	return ""
}

var pyPkgRe = regexp.MustCompile("`([a-z][a-z0-9_]{1,40})`")

// scaffoldPkgName: اسم الحزمة من النص لو مكتوب بين علامتين، وإلا من اسم المشروع.
func scaffoldPkgName(itemText, dir string) string {
	if m := pyPkgRe.FindStringSubmatch(itemText); m != nil {
		return m[1]
	}
	base := strings.ToLower(filepath.Base(dir))
	var b strings.Builder
	for _, r := range base {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else if r == '-' || r == ' ' || r == '.' {
			b.WriteRune('_')
		}
	}
	name := strings.Trim(b.String(), "_")
	if name == "" || (name[0] >= '0' && name[0] <= '9') {
		name = "pkg_" + name
	}
	return name
}

func pyprojectTemplate(pkg string) string {
	return `[build-system]
requires = ["setuptools>=68"]
build-backend = "setuptools.build_meta"

[project]
name = "` + pkg + `"
version = "0.1.0"
description = "` + pkg + `"
requires-python = ">=3.12"
dependencies = ["numpy>=2.2,<2.3"]

[project.optional-dependencies]
test = ["pytest>=8,<9"]

[tool.setuptools.packages.find]
where = ["src"]

[tool.pytest.ini_options]
testpaths = ["tests"]
pythonpath = ["src"]
`
}

const pyGitignore = `__pycache__/
*.pyc
*.pyo
.pytest_cache/
.venv/
venv/
build/
dist/
*.egg-info/
.env
`

const pyConftest = `"""إعداد مشترك للاختبارات: نفس البذرة في كل تشغيل عشان النتيجة تتكرر."""

import os
import random

import pytest

try:
    import numpy as np
except Exception:  # numpy مش منصّب: الاختبارات اللي مش محتاجاه تفضل شغالة
    np = None


@pytest.fixture(autouse=True)
def _fixed_seed():
    seed = int(os.environ.get("PYTHONHASHSEED", "0") or 0)
    random.seed(seed)
    if np is not None:
        np.random.seed(seed)
    yield
`

func packageJSONTemplate(pkg string) string {
	return `{
  "name": "` + pkg + `",
  "version": "0.1.0",
  "private": true,
  "type": "module",
  "scripts": {
    "test": "node --test"
  }
}
`
}

const nodeGitignore = `node_modules/
npm-debug.log
dist/
build/
.env
`

func goModTemplate(pkg string) string {
	return "module " + pkg + "\n\ngo 1.23\n"
}

const goGitignore = `*.exe
*.test
*.out
dist/
build/
.env
`

var scaffoldFileRe = regexp.MustCompile(`(?i)(pyproject\.toml|package\.json|go\.mod|setup\.py|\.gitignore)`)
var testPathRe = regexp.MustCompile(`(?i)(tests?/|test_[a-z0-9_]+\.py|[a-z0-9_]+_test\.go|spec\.(js|ts))`)

// scaffoldFileItem: النقطة بتعمل ملف تأسيس معروف، ومش بتعمل ملف تست.
//
// ملاحظة مهمة: النقطة اللي بتقول «pyproject.toml … وpytest 8.x» بتذكر pytest
// كاعتمادية، وكان ده يخليها تتحسب نقطة تست (فكانت تروح للموديل وتاخد 5 محاولات).
// المهم مش الكلمة، المهم هل النقطة بتكتب ملف تست ولا لأ.
var scaffoldVerbRe = regexp.MustCompile(`(?i)(إنشاء|انشاء|أنشئ|انشئ|اكتب|اضف|ضيف|create|add|generate|write|scaffold|set up|setup)`)

func scaffoldFileItem(itemText string) bool {
	if testPathRe.MatchString(itemText) {
		return false
	}
	// نص النقطة بيتقصر على الطلب نفسه: معيار القبول جزء تاني مش بيغيّر النوع
	head := itemText
	if i := strings.Index(head, "معيار القبول"); i > 0 {
		head = head[:i]
	}
	if i := strings.Index(head, "؛"); i > 0 {
		head = head[:i]
	}
	// نقطة التأسيس قصيرة وبتطلب ملف واحد بالاسم. نقطة كبيرة بتذكر package.json
	// وسط عشر خطوات تانية مش تأسيس — دي شغل كامل ولازم تروح للموديل.
	if len([]rune(head)) > 300 {
		return false
	}
	if len(scaffoldFileRe.FindAllString(head, -1)) != 1 {
		return false
	}
	if !scaffoldVerbRe.MatchString(head) {
		return false
	}
	return !negCaseNameRe.MatchString(itemText)
}

// scaffoldFilesFor: الملفات اللي البرنامج بيكتبها بنفسه للنقطة دي.
// بيرجّع فاضي لما النقطة مش تأسيس أو مش من النوع المعروف — وساعتها الشغل
// العادي بالموديل زي ما هو.
func scaffoldFilesFor(itemText, dir string) []fileOut {
	if !scaffoldFileItem(itemText) {
		return nil
	}
	stack := scaffoldStackOf(itemText)
	if stack == "" {
		return nil
	}
	pkg := scaffoldPkgName(itemText, dir)
	t := strings.ToLower(itemText)
	var out []fileOut
	add := func(path, content string) {
		out = append(out, fileOut{Path: path, Content: content})
	}
	switch stack {
	case "python":
		if strings.Contains(t, "pyproject") {
			add("pyproject.toml", pyprojectTemplate(pkg))
		}
		add(".gitignore", pyGitignore)
		if strings.Contains(t, "test") || strings.Contains(itemText, "اختبار") || strings.Contains(itemText, "تست") {
			add("tests/conftest.py", pyConftest)
		}
	case "node":
		if strings.Contains(t, "package.json") {
			add("package.json", packageJSONTemplate(pkg))
		}
		add(".gitignore", nodeGitignore)
	case "go":
		if strings.Contains(t, "go.mod") {
			add("go.mod", goModTemplate(pkg))
		}
		add(".gitignore", goGitignore)
	}
	// 214: قواعد المشروع في ملف واحد، بيتكتب مع التأسيس وبيتحقن في كل خطوة
	add(rulesFileName, rulesTemplate(stack))
	return out
}

// scaffoldItem: بيكتب القالب ويشغّل الفحوصات. بيرجّع true بس لما النقطة تتقبل
// فعلًا من غير أي نداء موديل. أي رفض بيرجّع false ويسيب الشغل العادي يكمل.
func (e *Engine) scaffoldItem(project, dir string, it PlanItem) bool {
	files := scaffoldFilesFor(it.Text, dir)
	if len(files) == 0 {
		return false
	}
	bdir := buildRoot(dir)
	var wrote []string
	for _, f := range files {
		full, relProj, relBuild, err := writeTarget(dir, bdir, f.Path)
		if err != nil || strings.HasPrefix(relProj, ".git/") {
			continue
		}
		if _, serr := os.Stat(full); serr == nil {
			continue // موجود: مش بنلمس ملف موجود، القالب زيادة بس
		}
		if ok, why := e.g.writeGate("البناء", relProj, len(files)); !ok {
			e.emit(project, "info", "النظام", "", it.Num, "قالب اتخطى: "+relProj+" — "+why)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			continue
		}
		if err := os.WriteFile(full, []byte(f.Content), 0o644); err != nil {
			continue
		}
		e.refreshFingerprint(project, dir, relProj)
		wrote = append(wrote, relBuild)
	}
	if len(wrote) == 0 {
		return false
	}
	e.emit(project, "write", "البناء", "", it.Num,
		"كتب: "+strings.Join(wrote, ", ")+" (المصدر: قالب جاهز من البرنامج — من غير موديل)")
	rs, err := e.Gates(dir)
	if err != nil {
		e.emit(project, "error", "الفحوصات", "", it.Num, err.Error())
		return false
	}
	failed, ftxt := itemFailedGates(rs)
	if len(failed) > 0 {
		// القالب مش كفاية: الشغل العادي هو اللي يكمّل، مش نعدّي النقطة بالساهل
		e.emit(project, "info", "الفحوصات", "", it.Num,
			"قالب التأسيس ماكفاش لوحده ("+firstLine(strings.TrimSpace(ftxt))+") — هنكمّل بالموديل")
		return false
	}
	passed := PassedIDs(rs)
	e.emit(project, "gate", "الفحوصات", "", it.Num,
		fmt.Sprintf("عدّى %d فحص، فشل 0 — من غير نداء موديل", len(passed)))
	if err := e.g.Mem.Accept(project, it.Num, passed, 0); err != nil {
		e.emit(project, "error", "النظام", "", it.Num, err.Error())
		return false
	}
	e.g.Mem.SaveCheckpoint(project, it.Num, "اتقبلت من قالب جاهز (من غير موديل)", "")
	if h, err := GitCommit(dir, fmt.Sprintf("النقطة %d: %s", it.Num, trunc(it.Text, 60))); err == nil && h != "" {
		e.emit(project, "info", "النظام", "", it.Num, "حفظنا نسخة (git "+h+")")
	}
	e.emit(project, "done", "المدير", "", it.Num,
		"النقطة "+fmt.Sprint(it.Num)+" اتقبلت ✓ (قالب جاهز — 0 نداء موديل)")
	return true
}
