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
	// السؤال بقى من ask_text: نفس ديالوج QInputDialog.getText بالظبط، بس خانة
	// الكتابة ليها اسم ثابت عشان UI Automation يقدر يكتب فيها (z149)
	for _, want := range []string{"ask_text(", `api("/api/projects/create"`, "existing", "بالفعل"} {
		if !strings.Contains(body, want) {
			t.Fatalf("إنشاء المشروع لازم يسأل عن الاسم ويرفض المكرر، ناقص %q", want)
		}
	}
	// الفحص بقى في مكان واحد: العربي مسموح، والرفض للي بيكسر اسم فولدر
	if !strings.Contains(body, "project_name_error") {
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
	// السبب الحقيقي بقى من السيرفر (api_fail_text): إيه اللي فشل، سبب السيرفر،
	// والخطوة الجاية. ممنوع ترجع صيغة «مفيش رد من البرنامج» اللي كانت بتخفي السبب.
	if !strings.Contains(body, "من غير نص سبب في الرد") || !strings.Contains(body, `api_fail_text("/api/rules/set")`) {
		t.Fatal("لازم يقول سبب مقروء في الحالتين")
	}
	if strings.Contains(body, "مفيش رد من البرنامج") {
		t.Fatal("لسه بيرمي السبب ويقول «مفيش رد من البرنامج»")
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
	// البحث بالنمط مش باسم الباراميتر: أي تغيير في اسم المتغير مش عيب منتج
	start := strings.Index(src, "def _on_send_done(self,")
	if start < 0 {
		t.Fatal("_on_send_done مش موجودة في الواجهة")
	}
	// 158: بنقرا جسم الدالة نفسها (من سطر التعريف لحد أول سطر بمسافة أقل)، مش
	// عدد حروف ثابت بعدها. عدد الحروف بيتغيّر مع نهايات السطور (CRLF على ويندوز)
	// فالتست كان بيفشل هناك من غير أي عيب في البرنامج.
	lines := strings.Split(strings.ReplaceAll(src[start:], "\r\n", "\n"), "\n")
	var body strings.Builder
	body.WriteString(lines[0])
	for _, ln := range lines[1:] {
		if strings.TrimSpace(ln) == "" {
			body.WriteString("\n")
			continue
		}
		if indent := len(ln) - len(strings.TrimLeft(ln, " \t")); indent <= 4 {
			break // أول سطر بره الدالة
		}
		body.WriteString("\n")
		body.WriteString(ln)
	}
	if !strings.Contains(body.String(), "self.chat.clear_error()") {
		t.Fatal("لازم يسيب الفقاعة هي اللي تقول خطأ الموديل، من غير تكرار")
	}
	if !strings.Contains(body.String(), "self.chat.show_error(") {
		t.Fatal("ومسار الفشل لازم يعرض السبب في مكانه الثابت")
	}
}

// 22 و23: عند 900×620 تلات أقسام كانت بتختفي من القايمة الجانبية من غير scroll، وقايمة
// الثيم كانت بتتقطع. الأزرار دلوقتي ليها حد أدنى للارتفاع، والقايمة نفسها ليها حد أدنى
// بيخلي QScrollArea تعمل scroll بدل ما تضغطهم لصفر.
func TestTheSidebarScrollsInsteadOfHidingSections(t *testing.T) {
	src := nativeSrc(t)
	// بعد التقسيمة: القايمة 7 صفحات مسطحة، والأقسام نفسها في NAV_SECTIONS.
	// البلوك اللي بيتقرا بقى من NAV_FLAT لحد Sidebar، وشرط السكرول زي ما هو.
	start := strings.Index(src, "NAV_FLAT = (")
	end := strings.Index(src, "class HomePage(QWidget):")
	if start < 0 || end < start {
		t.Fatal("مش لاقي Sidebar")
	}
	body := src[start:end]
	for _, want := range []string{
		"b.setMinimumHeight(26)",
		"navw.setMinimumHeight(need)",
		"self.themeBox.setMinimumHeight(30)",
		"QScrollArea()",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("القايمة الجانبية لازم تتحرك بدل ما تخفي أقسام، ناقص %q", want)
		}
	}
	// في NAV_SECTIONS كل قسم سطر فيه (المفتاح، العنوان، الشرح)، فالمقارنة على
	// المفتاح والعنوان بس
	// المفتاح هو اللي بيمنع القسم يضيع؛ العنوان ممكن يتغير مع التقسيمة
	for _, key := range []string{`("err",`, `("res",`, `("ops",`} {
		if !strings.Contains(body, key) {
			t.Fatalf("القسم %s لازم يفضل في القايمة", key)
		}
	}
}

// 25: العنوان الفرعي لكل صفحة كان بيتزغط جنب مربع المشروع لحد ما يتقطع
// (قيسناها: 25 بكسل في صفحة الشات والنص 246). الحل إنه يتنقل من صف العنوان
// لسطر لوحده بعرض الصفحة، من مكان واحد، والاختبار بيمسك لو رجع صف تاني.
func TestPageSubtitlesAreMovedOutOfTheHeaderRow(t *testing.T) {
	src := nativeSrc(t)
	if !strings.Contains(src, `if lbl.objectName() != "pageSub":`) {
		t.Fatal("مفيش مكان واحد بيلف على العناوين الفرعية")
	}
	for _, want := range []string{"lbl.setWordWrap(True)", "head.removeWidget(lbl)", "lay.insertWidget(pos, lbl)"} {
		if !strings.Contains(src, want) {
			t.Fatalf("العنوان الفرعي مش بيتنقل لسطر لوحده، ناقص %q", want)
		}
	}
	if strings.Contains(src, "setFixedWidth") && strings.Contains(src, "pageSub") {
		if i := strings.Index(src, "pageSub"); i > 0 && strings.Contains(src[i:i+400], "setFixedWidth") {
			t.Fatal("عنوان فرعي بعرض ثابت بيتقطع تاني")
		}
	}
	// العدد مش مربوط برقم: أي صفحة جديدة بتزود عنوان فرعي عادي. اللي بيتحقق منه
	// هو الشرط نفسه، إن كل عنوان فرعي بيتشال من صف الهيدر ويتحط في سطر لوحده،
	// والحد الأدنى بس بيتأكد إن الصفحات مش بتفقد عناوينها.
	if n := strings.Count(src, `setObjectName("pageSub")`); n < 14 {
		t.Fatalf("عدد العناوين الفرعية قلّ: %d", n)
	}
	if !strings.Contains(src, "for pg in ") || !strings.Contains(src, "self.stack") {
		t.Fatal("نقل العناوين لازم يلف على كل صفحات الستاك، مش صفحة صفحة")
	}
}

// api() كانت بتمسك URLError، وHTTPError وارث منه، فكل رسالة خطأ مكتوبة في
// الباك-إند كانت بتضيع والمستخدم يشوف «مفيش رد من البرنامج». الاختبار بيمسك
// الترتيب (HTTPError الأول) وبيمسك إن السبب والخطوة الجاية بيوصلوا للمستخدم.
func TestAPIKeepsTheServerErrorAndSaysWhatToDoNext(t *testing.T) {
	src := nativeSrc(t)
	iHTTP := strings.Index(src, "except urllib.error.HTTPError as e:")
	iURL := strings.Index(src, "except (urllib.error.URLError, ValueError, OSError) as e:")
	if iHTTP < 0 || iURL < 0 || iHTTP > iURL {
		t.Fatal("HTTPError لازم يتلقط قبل URLError، وإلا كود الحالة ورسالة السيرفر بيضيعوا")
	}
	for _, want := range []string{
		`"status": int(e.code)`,
		"server_error_text(raw)",
		"def api_fail_text(",
		"next_step_for(status, server_text)",
		"API_ERROR_HANDLER = self.apiError.emit",
		"def server_error_text(",
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("رسالة الفشل لازم تجيب سبب السيرفر والخطوة الجاية، ناقص %q", want)
		}
	}
	if strings.Contains(src, "مفيش رد من البرنامج —") {
		t.Fatal("لسه فيه «مفيش رد من البرنامج» بدل السبب الحقيقي")
	}
	if strings.Contains(src, `"جرّب تاني."`) {
		t.Fatal("لسه فيه «جرّب تاني» لوحدها من غير سبب وخطوة جاية")
	}
}
