package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// z182: بلوك كود مسوّر تحت عنوان بيبقى ملف بالمسار اللي في العنوان.
func TestZ182FencedBlockTakesThePathFromItsHeading(t *testing.T) {
	reply := "تمام، ده الملف:\n\n### healthservice/main_test.go\n```go\npackage main\n\nfunc TestX(t *testing.T) {}\n```\n"
	got := parseFencedFiles(reply, "")
	if len(got) != 1 {
		t.Fatalf("عدد الملفات المستخرجة %d: %+v", len(got), got)
	}
	if got[0].Path != "healthservice/main_test.go" {
		t.Fatalf("المسار غلط: %q", got[0].Path)
	}
	if !strings.Contains(got[0].Content, "func TestX") || got[0].Line != 4 {
		t.Fatalf("المحتوى أو رقم السطر غلط: %+v", got[0])
	}
}

// z182: من غير عنوان، المسار من أول سطر تعليق جوه البلوك.
func TestZ182FencedBlockTakesThePathFromAComment(t *testing.T) {
	reply := "```go\n// main.go\npackage main\n```\n"
	got := parseFencedFiles(reply, "ignored.go")
	if len(got) != 1 || got[0].Path != "main.go" {
		t.Fatalf("مسار التعليق مأخدش: %+v", got)
	}
}

// z182: من غير أي مسار، بنستخدم الملف اللي النقطة بتستهدفه.
func TestZ182FencedBlockFallsBackToTheItemTarget(t *testing.T) {
	reply := "```\nprint(1)\n```\n"
	got := parseFencedFiles(reply, "healthservice/main.py")
	if len(got) != 1 || got[0].Path != "healthservice/main.py" {
		t.Fatalf("ملوش مسار: %+v", got)
	}
	if p := targetPathFromItem("اكتب الملف healthservice/main.py فيه خدمة"); p != "healthservice/main.py" {
		t.Fatalf("مسار النقطة اتقرا غلط: %q", p)
	}
}

// z182: النقطة بتتقبل من رد فيه بلوك كود، والملف بيتكتب، والسطر بيتسجل في اللوج.
func TestZ182ItemAcceptsAFencedReply(t *testing.T) {
	g := testGW(t)
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 5, MinPass: 1,
		Gates: func(dir string) ([]GateResult, error) {
			return []GateResult{{ID: "build", Name: "go build", Applicable: true, Passed: true}}, nil
		},
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			if strings.Contains(msgs[0].Content, "مراجع مستقل") {
				return "VERDICT: PASS", "reviewer", nil
			}
			return "ده الملف:\n\n### main.go\n```go\npackage main\n\nfunc main() {}\n```\n", "fake-model", nil
		}}
	spec := "# سبي\nخدمة\n"
	dir := scProject(t, g, "p182", map[string]string{"SPEC.md": spec, "go.mod": "module x\n"})
	if err := writeFileForTest(dir, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p182", "# مرحلة\n1. اكتب main.go\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p182", Status: "running"}}
	e.mu.Lock()
	e.runs["p182"] = r
	e.mu.Unlock()
	if ok := e.workItem(ctx, r, "p182", dir, spec, PlanItem{Num: 1, Text: "اكتب main.go"}); !ok {
		t.Fatal("النقطة اترفضت والرد فيه كود")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "func main()") {
		t.Fatalf("الملف مش فيه الكود: %q", string(raw))
	}
	ev, _ := e.Events("p182", 0, 200)
	logged := false
	for _, x := range ev {
		if strings.Contains(x.Text, "استخرجت ملف من بلوك كود: main.go") {
			logged = true
		}
	}
	if !logged {
		t.Fatal("مفيش سطر بيقول إيه اللي اتاستخرج")
	}
}

// z182: لو مفيش كود خالص، طلب التصحيح بيسمّي الملف المطلوب بالحرف.
func TestZ182CorrectiveRequestNamesTheExpectedFile(t *testing.T) {
	g := testGW(t)
	var sawPath int32
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 2, MinPass: 1,
		Gates: func(dir string) ([]GateResult, error) { return []GateResult{}, nil },
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			last := msgs[len(msgs)-1].Content
			if strings.Contains(last, "ابعت الملف") && strings.Contains(last, "main_test.go") {
				atomic.AddInt32(&sawPath, 1)
			}
			return "مش هبعت ملفات.", "fake-model", nil
		}}
	spec := "# سبي\nخدمة\n"
	dir := scProject(t, g, "p182b", map[string]string{"SPEC.md": spec, "go.mod": "module x\n"})
	if err := writeFileForTest(dir, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p182b", "# مرحلة\n1. اكتب main_test.go\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p182b", Status: "running"}}
	e.mu.Lock()
	e.runs["p182b"] = r
	e.mu.Unlock()
	e.workItem(ctx, r, "p182b", dir, spec, PlanItem{Num: 1, Text: "اكتب main_test.go"})
	if atomic.LoadInt32(&sawPath) == 0 {
		t.Fatal("طلب التصحيح ماسمّاش الملف المطلوب")
	}
}
