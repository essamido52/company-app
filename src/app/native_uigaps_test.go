// أعطال النافذة الأصلية اللي الراد تيم لقطها من جوه البرنامج. كل واحد منهم بقى اختبار
// بيفشل لو رجع تاني: اسم مشروع مخترع، صفحة خطة مسدودة، ورسالة فشل فاضية.

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func nativeSrc(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "native", "zaynox_native.py"))
	if err != nil {
		t.Fatalf("الغلاف الأصلي جزء من البند: %v", err)
	}
	return string(b)
}

// 2: «+ مشروع جديد» كان بيعمل مشروع اسمه demoapp من غير ما يسأل.
func TestNewProjectAsksForANameAndRefusesADuplicate(t *testing.T) {
	src := nativeSrc(t)
	if strings.Contains(src, "demoapp") {
		t.Fatal("لسه فيه اسم مشروع مخترع جوه الكود")
	}
	start := strings.Index(src, "def create_project(self):")
	if start < 0 {
		t.Fatal("مفيش create_project")
	}
	body := src[start : start+2200]
	for _, want := range []string{"QInputDialog.getText", `api("/api/projects/create"`, "existing", "بالفعل"} {
		if !strings.Contains(body, want) {
			t.Fatalf("إنشاء المشروع لازم يسأل عن الاسم ويرفض المكرر، ناقص %q", want)
		}
	}
	if !strings.Contains(body, "re.match") {
		t.Fatal("مفيش فحص لشكل الاسم")
	}
}

// 1: صفحة الخطة كانت بتقول «دوس توليد الخطة» ومفيش زرار.
func TestThePlanPageIsNotADeadEnd(t *testing.T) {
	src := nativeSrc(t)
	start := strings.Index(src, "class PlanPage(QWidget):")
	end := strings.Index(src, "class ModelsPage(QWidget):")
	if start < 0 || end < start {
		t.Fatal("مش لاقي PlanPage")
	}
	body := src[start:end]
	for _, want := range []string{"ولّد الخطة", "روح للمواصفات", "self.on_gen", "self.on_spec"} {
		if !strings.Contains(body, want) {
			t.Fatalf("صفحة الخطة لازم تبقى فيها زرار توليد وزرار للمواصفات، ناقص %q", want)
		}
	}
	for _, want := range []string{"def gen_plan", "planDone", `self.plan.on_gen = self.gen_plan`, `self.plan.on_spec = lambda: self.goto("spec")`, `api("/api/plan/generate"`} {
		if !strings.Contains(src, want) {
			t.Fatalf("التوليد لازم يتوصل من صفحة الخطة، ناقص %q", want)
		}
	}
}

// 9: «احفظ قواعد المشروع» كان بيرجّع «فشل الحفظ: » فاضية من غير سبب.
func TestARefusedSaveAlwaysSaysWhy(t *testing.T) {
	src := nativeSrc(t)
	start := strings.Index(src, "def save_rules(self, scope):")
	if start < 0 {
		t.Fatal("مفيش save_rules")
	}
	body := src[start : start+1200]
	if strings.Contains(body, `"فشل الحفظ: " + str((r or {}).get("error", ""))`) {
		t.Fatal("لسه بيطبع رسالة فاضية لما مفيش سبب")
	}
	if !strings.Contains(body, "من غير سبب واضح") || !strings.Contains(body, "مفيش رد من البرنامج") {
		t.Fatal("لازم يقول سبب مقروء في الحالتين")
	}
}
