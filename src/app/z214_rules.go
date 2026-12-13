package app

// 214: ملف قواعد واحد للمشروع (AGENTS.md) بيتكتب مرة، وبيتحقن نصًا في برومبت
// كل خطوة. قبل كده القواعد كانت متفرقة: سطر الأدوات، ومراجع التصميم، وتلميحات
// المسارات والدوال. الملف بيخلي القاعدة واحدة ومكتوبة في مكان المستخدم يقدر
// يقراه ويعدّله بنفسه — والتعديل بتاعه بيسري على الشغل كله بعد كده.

import (
	"os"
	"path/filepath"
	"strings"
)

const rulesFileName = "AGENTS.md"

// rulesTemplate: القواعد الثابتة لمشروع جديد. مش قواعد عامة إنشائية: كل سطر
// هنا حاجة البرنامج نفسه بيتحاسب عليها في الفحوصات.
func rulesTemplate(stack string) string {
	var b strings.Builder
	b.WriteString("# قواعد المشروع\n\n")
	b.WriteString("الملف ده بيتقرا ويستخدم في كل خطوة. عدّله وقت ما تحب — التعديل بيسري على الشغل الجاي كله.\n\n")
	b.WriteString("## ممنوع\n")
	b.WriteString("- أي سر أو مفتاح أو توكن في الكود أو في اللوج.\n")
	b.WriteString("- TODO أو FIXME أو \"مش متنفذ\" أو دالة فاضية كحل مؤقت.\n")
	b.WriteString("- بيانات وهمية أو نتايج متظاهرة إنها حقيقية، أو اختبار بيتخطى نفسه.\n")
	b.WriteString("- تعطيل أي فحص أو كتم أي خطأ عشان الكود يعدّي.\n")
	b.WriteString("- كود مش مستخدم، أو تكرار منطق موجود بالفعل.\n\n")
	b.WriteString("## مطلوب\n")
	b.WriteString("- أصغر تغيير بيحقق المطلوب، ومحدش بيلمس حاجة مالهاش لازمة.\n")
	b.WriteString("- كل نقطة معاها اختبار بيفشل قبل التصليح وينجح بعده.\n")
	b.WriteString("- أسماء واضحة، ودالة واحدة لكل مسؤولية.\n")
	switch stack {
	case "python":
		b.WriteString("- Python 3.12، والحزم في `pyproject.toml`، والاختبارات في `tests/` بـpytest.\n")
	case "node":
		b.WriteString("- Node، والأوامر في `package.json`، والاختبارات `node --test`.\n")
	case "go":
		b.WriteString("- Go، والاختبارات `_test.go` جنب الكود، و`go vet` بينضف.\n")
	}
	b.WriteString("\n## طريقة الشغل\n")
	b.WriteString("- اقرا الملفات الموجودة قبل ما تكتب، وكمّل عليها بدل ما تبدأ من الأول.\n")
	b.WriteString("- لو محتاج مكتبة جديدة، قولها الأول؛ مفيش اعتمادية بتتضاف من غير موافقة.\n")
	return b.String()
}

// rulesContext: نص الملف زي ما هو، بسقف عشان البرومبت ما يتضخمش.
// لو الملف مش موجود، بيرجّع سطر واحد صريح بدل ما يعدّي بصمت.
func (e *Engine) rulesContext(dir string) string {
	full, err := safeJoin(dir, rulesFileName)
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(full)
	if err != nil {
		return "\nقواعد المشروع: مفيش ملف " + rulesFileName + " في المشروع لحد دلوقتي."
	}
	txt := strings.TrimSpace(string(b))
	if txt == "" {
		return "\nقواعد المشروع: ملف " + rulesFileName + " فاضي."
	}
	return "\nقواعد المشروع (" + rulesFileName + "):\n" + trunc(txt, 4000)
}

// ensureRulesFile: بيكتب الملف لو مش موجود. ملف موجود مايتلمسش أبدًا.
func (e *Engine) ensureRulesFile(project, dir, stack string) bool {
	full, err := safeJoin(dir, rulesFileName)
	if err != nil {
		return false
	}
	if _, serr := os.Stat(full); serr == nil {
		return false
	}
	if ok, why := e.g.writeGate("البناء", rulesFileName, 1); !ok {
		e.emit(project, "info", "النظام", "", 0, "ملف القواعد اتخطى: "+why)
		return false
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return false
	}
	if err := os.WriteFile(full, []byte(rulesTemplate(stack)), 0o644); err != nil {
		return false
	}
	e.refreshFingerprint(project, dir, rulesFileName)
	return true
}
