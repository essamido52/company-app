package app

// 5: the error and lesson rule base. A failure is recorded, fixed, and closed only with a
// regression test; model defects are named by rule; the open rules are read before each step.

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestALessonCannotCloseWithoutARegressionTest(t *testing.T) {
	g := testGW(t)
	id, err := g.addLessonRow("الرد رجع فاضي والمستخدم شاف صمت", "لو الرد رجع فاضي اعتبره فشل وقولها")
	if err != nil || id == 0 {
		t.Fatalf("الدروس لازم تتسجل: %v %d", err, id)
	}
	if err := g.closeLessonRow(id, ""); err == nil {
		t.Fatal("مايتقفلش من غير تست")
	}
	if err := g.closeLessonRow(id, "مش تست"); err == nil {
		t.Fatal("مايتقفلش باسم مش اسم تست")
	}
	if err := g.closeLessonRow(999999, "TestSomethingThatProvesIt"); err == nil {
		t.Fatal("درس مش موجود مايتقفلش")
	}
	if err := g.closeLessonRow(id, "TestSomethingThatProvesIt"); err != nil {
		t.Fatalf("بتست رجوع يتقفل: %v", err)
	}
	var test string
	if err := g.Mem.DB.QueryRow(`SELECT test FROM lessons_closure WHERE lesson_id=?`, id).Scan(&test); err != nil || test != "TestSomethingThatProvesIt" {
		t.Fatalf("القفل لازم يتسجل مع اسم التست: %v %q", err, test)
	}
	if rules := g.openLessonRules(); len(rules) != 0 {
		t.Fatalf("المقفول مش مفتوح: %v", rules)
	}
}

func TestOpenLessonsAreReadBeforeTheStep(t *testing.T) {
	setHome(t, t.TempDir())
	var seen []Msg
	g, _ := planGW(t, func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		seen = append([]Msg{}, msgs...)
		return "تمام", "m", nil
	})
	if _, err := g.addLessonRow("الموديل رجّع JSON بايظ", "اطلب صيغة صريحة وأعد المحاولة مرة واحدة بس"); err != nil {
		t.Fatal(err)
	}
	if w := call(g, "/api/chat/send", map[string]string{"project": "pp", "text": "كمّل"}); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	var sys string
	for _, m := range seen {
		if m.Role == "system" {
			sys += m.Content + "\n"
		}
	}
	if !strings.Contains(sys, "أعد المحاولة مرة واحدة بس") {
		t.Fatalf("الدرس المفتوح لازم يتقرا قبل الخطوة: %s", sys)
	}
}

func TestAClosedLessonIsNotReadBeforeTheStep(t *testing.T) {
	g := testGW(t)
	id, _ := g.addLessonRow("خطأ قديم", "قاعدة قديمة اتصلحت")
	if err := g.closeLessonRow(id, "TestSomethingThatProvesIt"); err != nil {
		t.Fatal(err)
	}
	if s := g.lessonsBeforeStep(); strings.Contains(s, "قاعدة قديمة اتصلحت") {
		t.Fatalf("المقفول مش محتاج يتقرا: %s", s)
	}
}

func TestModelDefectsAreNamedByRule(t *testing.T) {
	cases := map[string]string{
		"context_length_exceeded: maximum context length is 8192": "نافذة الموديل",
		"429 Too Many Requests":                                   "حد الطلبات",
		"invalid json: unexpected token <":                        "JSON",
		"finish_reason=length":                                    "اتقطع",
		"context deadline exceeded":                               "مهلة",
		"Unauthorized 401 invalid api key":                        "المفتاح مرفوض",
		"":                                                        "فاضي",
		"something weird happened":                                "",
	}
	for in, want := range cases {
		got := modelDefectRule(in)
		if want == "" {
			if got != "" {
				t.Errorf("%q: مفيش قاعدة ليه، مايخترعش: %s", in, got)
			}
			continue
		}
		if !strings.Contains(got, want) {
			t.Errorf("%q: عايز قاعدة فيها %q، طلع %q", in, want, got)
		}
	}
}

func TestTheLessonsRouteRecordsAndCloses(t *testing.T) {
	g := testGW(t)
	w := call(g, "/api/lessons", map[string]string{"what": "البرنامج قفل في نص الشغل", "rule": "احفظ الحالة قبل أي خطوة طويلة"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	var id int64
	g.Mem.DB.QueryRow(`SELECT id FROM lessons ORDER BY id DESC LIMIT 1`).Scan(&id)
	r := localReq("GET", "http://127.0.0.1/api/lessons", nil)
	r.Header.Set("X-Owner-Token", g.ownerToken)
	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, r)
	if body := rec.Body.String(); !strings.Contains(body, "احفظ الحالة قبل أي خطوة طويلة") {
		t.Fatalf("الدرس لازم يبان: %s", body)
	}
	if w := call(g, "/api/lessons", map[string]string{"what": "بدون قاعدة"}); w.Code != 422 {
		t.Fatalf("درس من غير قاعدة مرفوض: %d %s", w.Code, w.Body.String())
	}
	if w := call(g, "/api/lessons", map[string]any{"close": id}); w.Code != 422 {
		t.Fatalf("قفل من غير تست مرفوض: %d %s", w.Code, w.Body.String())
	}
	if w := call(g, "/api/lessons", map[string]any{"close": id, "test": "TestSomethingThatProvesIt"}); w.Code != 200 {
		t.Fatalf("قفل بتست مقبول: %d %s", w.Code, w.Body.String())
	}
}
