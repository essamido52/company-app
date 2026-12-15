package app

// z247: فئة «افتراض المنصة» في التستات، زي حارس نهايات السطور.
//
// التست اللي بيلمس حاجة موجودة على نظام واحد بس (DPAPI، أو أمر sh/python3)
// لازم يسأل الأول: إحنا على أي منصة؟ (runtime.GOOS) أو الأداة دي موجودة؟
// (exec.LookPath). لو افترض إن لينكس هي الحالة الوحيدة، الفحص بيفشل على
// ويندوز من غير أي عيب في المنتج — وده اللي حصل في CI.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// platformMarkers: حاجات موجودة على منصة واحدة بس.
var platformMarkers = []string{
	"dpapi", "cryptprotectdata", "cryptunprotectdata",
	`exec.command("sh"`, `exec.command("bash"`, `exec.command("python3"`,
	`exec.command("/bin/sh"`, `lookpath("sh")`, `lookpath("python3")`,
}

// permForcesFailure: أذونات ملفات بتستخدم كوسيلة لفرض فشل. على ويندوز المجلد
// 0o555 بيفضل قابل للكتابة، فالتست بيفشل هناك من غير أي عيب في المنتج.
// بيمسك os.Chmod وأي وضع octal مقيد زي 0o555 / 0o444 / 0o500 / 0o000.
// (الصيغة القديمة 0555 مش مستخدمة في الشجرة، فمش بنطاردها.)
var permForcesFailure = regexp.MustCompile(`os\.Chmod|0o[0-7]?[045][045][045]\b`)

// hardcodedPlatform: مقارنة مباشرة باسم منصة بدل runtime.GOOS.
var hardcodedPlatform = regexp.MustCompile(`[!=]=\s*"(windows|linux|darwin|win32)"`)

func TestTestsConsultThePlatformBeforeAssertingOnIt(t *testing.T) {
	files, _ := filepath.Glob("*_test.go")
	var bad []string
	for _, f := range files {
		if f == "platform_guard_test.go" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		src := normalizeRepoText(string(b))
		// ملفات مقيّدة ببناء منصة معينة (//go:build windows): المنصة متحددة
		// في الملف نفسه، مش محتاجة سؤال.
		if strings.Contains(src[:min(200, len(src))], "//go:build") {
			continue
		}
		// تست بيزيّف المنصة بنفسه (fakeEnv) بيقارن باسم منصة عن قصد: هو مش
		// بيسأل عن المنصة الحقيقية، هو بيعمل واحدة. مش حالتنا هنا.
		fakesPlatform := strings.Contains(strings.ToLower(src), "fakeenv(")
		for i, line := range strings.Split(src, "\n") {
			if !fakesPlatform && hardcodedPlatform.MatchString(line) && !strings.Contains(line, "runtime.GOOS") {
				bad = append(bad, f+":"+itoa(i+1)+" — مقارنة باسم منصة ثابت: "+strings.TrimSpace(line))
			}
		}
		fset := token.NewFileSet()
		af, err := parser.ParseFile(fset, f, src, 0)
		if err != nil {
			continue
		}
		for _, d := range af.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil || !strings.HasPrefix(fd.Name.Name, "Test") {
				continue
			}
			body := strings.ToLower(src[fset.Position(fd.Pos()).Offset:fset.Position(fd.End()).Offset])
			// الكود بس: تعليق فيه مثال على وضع مقيد مش كود بيفرض فشل.
			body = commentless(body)
			// z257: أذونات الملفات مش طريقة لفرض فشل على منصتين. لو التست بيستخدمها
			// لازم يكون متحمي بمنصة صريحة (runtime.GOOS)، وإلا الطريقة تتغيّر.
			if permForcesFailure.MatchString(body) && !strings.Contains(body, "runtime.goos") {
				bad = append(bad, f+": "+fd.Name.Name+" بيفرض فشل بأذونات ملفات — الطريقة دي مش شغالة على ويندوز؛ استخدم مسار غير صالح أو حقن دالة بتفشل")
			}
			hit := ""
			for _, m := range platformMarkers {
				if strings.Contains(body, m) {
					hit = m
					break
				}
			}
			if hit == "" {
				continue
			}
			if strings.Contains(body, "runtime.goos") || strings.Contains(body, "exec.lookpath") {
				continue
			}
			bad = append(bad, f+": "+fd.Name.Name+" بيستخدم "+hit+" من غير ما يسأل runtime.GOOS أو exec.LookPath")
		}
	}
	if len(bad) > 0 {
		t.Fatalf("تستات بتفترض منصة واحدة من غير ما تسألها:\n%s", strings.Join(bad, "\n"))
	}
}

// commentless: بيشيل تعليقات السطر الواحد عشان الحارس يقرا الكود مش الكلام عنه.
func commentless(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if j := strings.Index(l, "//"); j >= 0 {
			lines[i] = l[:j]
		}
	}
	return strings.Join(lines, "\n")
}
