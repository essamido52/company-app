package app

// z237: أرخص فحص ممكن بعد الكتابة وقبل أي أداة.
//
// قبل كده أول حاجة بتحصل بعد ما الموديل يكتب ملفات هي gofmt، وبعدها تركيب الأدوات،
// وبعدها الفحوصات الكاملة (بناء + lint + تستات). لو الملف فيه خطأ نحوي واحد، البرنامج
// كان بياخد كل الطريق ده (وتركيب Go ممكن ياخد دقايق) عشان يرجع بنفس الرسالة.
// الفحص ده بيقرا الملفات اللي اتكتبت في نفس العملية (go/parser) وبيرجّع السبب فورًا،
// فالمحاولة الجاية بتبدأ من التصحيح الصح بدل ما تحرق وقت ونداءات.

import (
	"go/parser"
	"go/token"
	"os"
	"strings"
)

// quickSyntaxProblem بيرجّع سبب مختصر لو أي ملف Go اتكتب مش سليم نحويًا، وفاضي لو كله سليم.
func quickSyntaxProblem(dir string, files []writtenFile) string {
	for _, f := range files {
		if !strings.HasSuffix(f.Path, ".go") {
			continue
		}
		// ملفات التست بتتحقق لما التستات تشتغل، ومش كل نقطة بتطلب تشغيلها. الفحص ده
		// لكود المنتج: هو اللي بيتحاكم عليه قبل أي أداة.
		if strings.HasSuffix(f.Path, "_test.go") {
			continue
		}
		full, err := safeJoin(dir, f.Path)
		if err != nil {
			continue
		}
		src, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		if _, perr := parser.ParseFile(token.NewFileSet(), full, src, parser.AllErrors); perr != nil {
			return "الكود مش سليم نحويًا في " + f.Path + ": " + firstLines(perr.Error(), 2)
		}
	}
	return ""
}
