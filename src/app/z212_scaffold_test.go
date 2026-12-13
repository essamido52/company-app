package app

import (
	"context"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// 212: نقطة التأسيس (pyproject.toml و.gitignore وهيكل التستات) البرنامج بيكتبها
// بنفسه، والموديل مايتسألش عنها خالص: صفر نداء.
func TestZ212ScaffoldItemIsWrittenWithoutAnyModelCall(t *testing.T) {
	g := testGW(t)
	var calls int32
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 5, MinPass: 1,
		Gates: func(dir string) ([]GateResult, error) {
			return []GateResult{{ID: "build", Name: "فحص البناء", Applicable: true, Passed: true}}, nil
		},
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			atomic.AddInt32(&calls, 1)
			return "", "", errNoModels
		}}
	spec := "# سبي\n"
	dir := scProject(t, g, "p212", map[string]string{"SPEC.md": spec})
	if err := writeFileForTest(dir, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p212", "# مرحلة\n1. إنشاء pyproject.toml\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p212", Status: "running"}}
	e.mu.Lock()
	e.runs["p212"] = r
	e.mu.Unlock()

	item := PlanItem{Num: 1, Phase: "التأسيس", Step: "1",
		Text: "إنشاء `pyproject.toml` لتعريف حزمة `tiny_lm` ومتطلبات Python 3.12 وNumPy وpytest"}
	if ok := e.workItem(ctx, r, "p212", dir, spec, item); !ok {
		t.Fatal("نقطة التأسيس اترفضت")
	}
	if n := atomic.LoadInt32(&calls); n != 0 {
		t.Fatalf("الموديل اتسأل %d مرة في نقطة تأسيس", n)
	}
	pp := scRead(t, filepath.Join(dir, "pyproject.toml"))
	for _, want := range []string{`name = "tiny_lm"`, "requires-python", "pytest", "numpy"} {
		if !strings.Contains(pp, want) {
			t.Fatalf("pyproject ناقص %q:\n%s", want, pp)
		}
	}
	if gi := scRead(t, filepath.Join(dir, ".gitignore")); !strings.Contains(gi, "__pycache__") {
		t.Fatalf(".gitignore مش مكتوب:\n%s", gi)
	}
	// السجل بيقول صريح إن الشغل كان من غير موديل
	ev, err := e.Events("p212", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, x := range ev {
		if strings.Contains(x.Text, "0 نداء موديل") || strings.Contains(x.Text, "من غير موديل") {
			found = true
		}
	}
	if !found {
		t.Fatalf("السجل مش بيقول إنها اتكتبت من غير موديل: %+v", ev)
	}
}

// 212: ملف موجود مش بيتمسح ولا بيتكتب فوقه — القالب زيادة بس.
func TestZ212ScaffoldNeverOverwritesAnExistingFile(t *testing.T) {
	g := testGW(t)
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 5, MinPass: 1,
		Gates: func(dir string) ([]GateResult, error) {
			return []GateResult{{ID: "build", Name: "فحص البناء", Applicable: true, Passed: true}}, nil
		},
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			return "", "", errNoModels
		}}
	spec := "# سبي\n"
	mine := "[project]\nname = \"يدي\"\nversion = \"9.9\"\n"
	dir := scProject(t, g, "p212b", map[string]string{"SPEC.md": spec, "pyproject.toml": mine})
	if err := writeFileForTest(dir, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p212b", "# مرحلة\n1. إنشاء pyproject.toml\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p212b", Status: "running"}}
	e.mu.Lock()
	e.runs["p212b"] = r
	e.mu.Unlock()
	e.workItem(ctx, r, "p212b", dir, spec, PlanItem{Num: 1, Text: "إنشاء `pyproject.toml` لتعريف الحزمة"})
	if got := scRead(t, filepath.Join(dir, "pyproject.toml")); got != mine {
		t.Fatalf("ملف المستخدم اتغيّر:\n%s", got)
	}
}

// 212: نقطة كود أو نقطة تستات مش تأسيس — بتفضل للموديل.
func TestZ212CodeAndTestItemsAreNotScaffolded(t *testing.T) {
	dir := t.TempDir()
	for _, item := range []string{
		"تنفيذ multi-head self-attention في `src/tiny_lm/model.py`",
		"إنشاء `tests/test_tokenizer.py` لاختبار التوكنيزر",
		"إضافة embeddings وlayer normalization إلى `src/tiny_lm/model.py`",
	} {
		if f := scaffoldFilesFor(item, dir); len(f) != 0 {
			t.Fatalf("نقطة مش تأسيس اتكتبت من قالب: %q -> %+v", item, f)
		}
	}
	// ونقطة تأسيس معروفة بتطلع ملفات
	if f := scaffoldFilesFor("إنشاء `pyproject.toml` للحزمة", dir); len(f) == 0 {
		t.Fatal("نقطة pyproject ماتكتبتش من قالب")
	}
	if f := scaffoldFilesFor("إنشاء `package.json` لمشروع Node", dir); len(f) == 0 {
		t.Fatal("نقطة package.json ماتكتبتش من قالب")
	}
	if f := scaffoldFilesFor("إنشاء `go.mod` للوحدة", dir); len(f) == 0 {
		t.Fatal("نقطة go.mod ماتكتبتش من قالب")
	}
}
