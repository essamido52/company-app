package app

// z239: ذاكرة القرارات — القرار اللي اتاخد في مشروع بيرجع للموديل في خطوات نفس
// المشروع، ومابيسربش لمشروع تاني، والقرارات العامة بتوصل للكل.
// قبل كده القرار كان بيتسجل للمستخدم بس ومابيتقراش في أي برومبت، فالموديل كان
// بيعيد نفس القرار من الأول في كل خطوة.

import (
	"fmt"
	"strings"
	"testing"
)

func TestStepPromptCarriesProjectDecisionsOnly(t *testing.T) {
	g := testGW(t)
	dir := t.TempDir()
	g.logDecisionFor("proj-a", "plan", "قررنا SQLite مش Postgres", "أبسط ومحتاجين صفر إعداد")
	g.logDecisionFor("proj-b", "plan", "قررنا Redis للكاش", "المشروع التاني محتاج سرعة")
	g.logDecision("account", "اتضاف حساب مجاني", "المستخدم دخّله")

	e := g.engine()
	item := PlanItem{Num: 1, Phase: "تأسيس", Step: "1", Text: "اعمل أول ملف"}
	a := e.stepPrompt("proj-a", "المواصفات", dir, item, "")
	if !strings.Contains(a, "SQLite") {
		t.Fatalf("قرار المشروع مش في برومبت خطوته:\n%.400s", a)
	}
	if strings.Contains(a, "Redis") {
		t.Fatal("قرار مشروع تاني اتسرب لبرومبت المشروع ده")
	}
	if !strings.Contains(a, "حساب مجاني") {
		t.Fatal("القرار العام مش واصل لأي مشروع")
	}

	b := e.stepPrompt("proj-b", "المواصفات", dir, item, "")
	if !strings.Contains(b, "Redis") {
		t.Fatal("قرار المشروع التاني مش في برومبت خطوته")
	}
	if strings.Contains(b, "SQLite") {
		t.Fatal("قرار المشروع الأول اتسرب للتاني")
	}
}

func TestDecisionMemoryIsCappedAndNewestWins(t *testing.T) {
	g := testGW(t)
	for i := 1; i <= 12; i++ {
		g.logDecisionFor("proj-c", "run", fmt.Sprintf("قرار رقم %d", i), "سبب")
	}
	ctx := g.decisionsContext("proj-c", 8)
	if ctx == "" {
		t.Fatal("مفيش ذاكرة قرارات خالص")
	}
	if strings.Contains(ctx, "قرار رقم 1 ") || strings.Contains(ctx, "قرار رقم 4 ") {
		t.Fatalf("الذاكرة بتاخد أقدم القرارات بدل أحدثها:\n%s", ctx)
	}
	if !strings.Contains(ctx, "قرار رقم 12") || !strings.Contains(ctx, "قرار رقم 5") {
		t.Fatalf("أحدث ٨ قرارات مش موجودة:\n%s", ctx)
	}
	if n := strings.Count(ctx, "\n- ["); n != 8 {
		t.Fatalf("عدد القرارات في الذاكرة %d، والمطلوب 8", n)
	}
}
