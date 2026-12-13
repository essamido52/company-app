package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 214: ملف قواعد المشروع بيتكتب مرة، وبيتحقن نصًا في برومبت كل خطوة.
func TestZ214RulesFileIsWrittenAndInjectedIntoEveryStep(t *testing.T) {
	// 1) القالب فيه الممنوعات اللي الفحوصات بتتحاسب عليها
	tpl := rulesTemplate("python")
	for _, want := range []string{"TODO", "بيانات وهمية", "مفتاح", "اختبار", "AGENTS"} {
		if want != "AGENTS" && !strings.Contains(tpl, want) {
			t.Fatalf("قالب القواعد ناقص %q:\n%s", want, tpl)
		}
	}

	// 2) التأسيس بيكتب الملف مع القالب
	for _, item := range []string{
		"إنشاء `pyproject.toml` للحزمة",
		"إنشاء `package.json` للمشروع",
		"إنشاء `go.mod` للوحدة",
	} {
		dir := t.TempDir()
		found := false
		for _, f := range scaffoldFilesFor(item, dir) {
			if f.Path == rulesFileName {
				found = true
			}
		}
		if !found {
			t.Fatalf("ملف القواعد ماتكتبش مع %q", item)
		}
	}

	// 3) ملف موجود مايتكتبش فوقه
	g := testGW(t)
	g.Eng = &Engine{g: g, runs: map[string]*Run{}}
	e := g.Eng
	mine := "# قواعدي أنا\n- ممنوع أي مكتبة جديدة\n"
	dir := scProject(t, g, "p214", map[string]string{rulesFileName: mine})
	if e.ensureRulesFile("p214", dir, "python") {
		t.Fatal("القالب كتب فوق ملف المستخدم")
	}
	if got := scRead(t, filepath.Join(dir, rulesFileName)); got != mine {
		t.Fatalf("ملف المستخدم اتغيّر:\n%s", got)
	}
	if got := e.rulesContext(dir); !strings.Contains(got, "ممنوع أي مكتبة جديدة") {
		t.Fatalf("نص المستخدم مش داخل في السياق:\n%s", got)
	}

	// 4) والبرومبت الفعلي لكل خطوة فيه الملف
	var prompt string
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 1, MinPass: 0,
		Gates: func(string) ([]GateResult, error) { return []GateResult{}, nil },
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			if prompt == "" {
				prompt = msgs[len(msgs)-1].Content
			}
			return "=== FILE: notes.md ===\nشغل\n=== END ===\n", "fake", nil
		}}
	spec := "# سبي\n"
	dir2 := scProject(t, g, "p214b", map[string]string{"SPEC.md": spec, rulesFileName: mine})
	if err := writeFileForTest(dir2, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p214b", "# مرحلة\n1. اكتب notes.md\n"); err != nil {
		t.Fatal(err)
	}
	e2 := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e2, cancel: cancel, st: RunState{Project: "p214b", Status: "running"}}
	e2.mu.Lock()
	e2.runs["p214b"] = r
	e2.mu.Unlock()
	e2.workItem(ctx, r, "p214b", dir2, spec, PlanItem{Num: 1, Text: "اكتب notes.md"})
	if !strings.Contains(prompt, "قواعد المشروع ("+rulesFileName+")") {
		t.Fatalf("البرومبت مش فيه عنوان ملف القواعد:\n%.300s", prompt)
	}
	if !strings.Contains(prompt, "ممنوع أي مكتبة جديدة") {
		t.Fatalf("نص ملف القواعد مش داخل في البرومبت:\n%.300s", prompt)
	}
}

// 214: مشروع من غير ملف قواعد: البرنامج بيقولها صريحة، مش بيعدّي بصمت.
func TestZ214MissingRulesFileIsSaidOutLoud(t *testing.T) {
	g := testGW(t)
	e := &Engine{g: g, runs: map[string]*Run{}}
	dir := t.TempDir()
	got := e.rulesContext(dir)
	if !strings.Contains(got, "مفيش ملف") {
		t.Fatalf("غياب الملف مش متقال: %q", got)
	}
	_ = os.Remove(filepath.Join(dir, "nothing"))
}
