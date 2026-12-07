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

// 12 و24: مفيش مكان ثابت للخطأ كان بيخلي الرسائل تروح في placeholder الخانة وتختفي أول
// حرف، والخطأ نفسه كان بيتقال مرتين (فقاعة + خانة). دلوقتي فيه مكان واحد تحت الخانة،
// والـplaceholder للـhint بس.
func TestErrorsHaveOneFixedPlaceAndNeverAPlaceholder(t *testing.T) {
	src := nativeSrc(t)
	for _, want := range []string{
		"self.errLine = QLabel(\"\")",
		"def show_error(self, msg, kind=",
		"def clear_error(self):",
		"cvl.addWidget(self.errLine)",
		`#composerStatus[kind="error"]`,
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("مكان الخطأ الثابت ناقص: %q", want)
		}
	}
	for i, ln := range strings.Split(src, "\n") {
		if !strings.Contains(ln, "setPlaceholderText") {
			continue
		}
		for _, bad := range []string{"فشل", "مفيش رد", "اتصدّرت", "بيفكر", "اعمل مشروع", "مستني الرد"} {
			if strings.Contains(ln, bad) {
				t.Fatalf("سطر %d بيحط خطأ أو حالة في placeholder: %s", i+1, strings.TrimSpace(ln))
			}
		}
	}
	// الفقاعة بتحمل خطأ الموديل، فمايتقالش تاني في سطر الخطأ
	start := strings.Index(src, "def _on_send_done(self, r):")
	body := src[start : start+900]
	if !strings.Contains(body, "self.chat.clear_error()") {
		t.Fatal("لازم يسيب الفقاعة هي اللي تقول خطأ الموديل، من غير تكرار")
	}
}

// 22 و23: عند 900×620 تلات أقسام كانت بتختفي من القايمة الجانبية من غير scroll، وقايمة
// الثيم كانت بتتقطع. الأزرار دلوقتي ليها حد أدنى للارتفاع، والقايمة نفسها ليها حد أدنى
// بيخلي QScrollArea تعمل scroll بدل ما تضغطهم لصفر.
func TestTheSidebarScrollsInsteadOfHidingSections(t *testing.T) {
	src := nativeSrc(t)
	start := strings.Index(src, "class Sidebar(QWidget):")
	end := strings.Index(src, "class HomePage(QWidget):")
	if start < 0 || end < start {
		t.Fatal("مش لاقي Sidebar")
	}
	body := src[start:end]
	for _, want := range []string{
		"b.setMinimumHeight(34)",
		"navw.setMinimumHeight(navLay.sizeHint().height())",
		"self.themeBox.setMinimumHeight(30)",
		"QScrollArea()",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("القايمة الجانبية لازم تتحرك بدل ما تخفي أقسام، ناقص %q", want)
		}
	}
	for _, key := range []string{`("err", "الأخطاء والدروس")`, `("res", "النتائج والنسخ")`, `("ops", "التشغيل")`} {
		if !strings.Contains(body, key) {
			t.Fatalf("القسم %s لازم يفضل في القايمة", key)
		}
	}
}
