package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// z195: نقطة توسيع اختبار في main_test.go — الملف فيه سيرفر وده مش خروج عن النطاق.
func TestZ195TestExpansionItemMayContainAServer(t *testing.T) {
	item := "وسّع الاختبار في main_test.go ليتحقق من فشل الاختبار عند اختلاف الحالة أو نص الاستجابة، وينجح go test ./..."
	files := []fileOut{{Path: "main_test.go", Content: "package main\n\nimport (\n\t\"net/http/httptest\"\n\t\"testing\"\n)\n\nfunc TestHealth(t *testing.T) { _ = httptest.NewRecorder() }\n"}}
	if why := itemScopeViolation(item, files); why != "" {
		t.Fatalf("ملف تست اترفض خارج النطاق: %s", why)
	}
	if why := helloWorldViolation(item, files); why != "" {
		t.Fatalf("ملف تست اترفض لطلب handler: %s", why)
	}
}

// z195: نقطة Node بتقول «طلب HTTP فعلي» و«/health» من غير كلمة سيرفر — برضه نقطة HTTP.
func TestZ195HTTPRequestItemIsRecognised(t *testing.T) {
	item := "ضيف تست في test/health.test.js يعمل طلب HTTP فعلي على /health ويتحقق من الرد"
	if !itemWantsServer(item) {
		t.Fatal("نقطة طلب HTTP ماتعرفتش")
	}
	files := []fileOut{{Path: "test/health.test.js", Content: "const {test}=require('node:test');\nconst http=require('node:http');\ntest('h',()=>{ http.createServer(()=>{}); });\n"}}
	if why := itemScopeViolation(item, files); why != "" {
		t.Fatalf("ملف تست Node اترفض خارج النطاق: %s", why)
	}
}

// z195: مفيش رجوع لحالات 194: اسم باكدج فيه http مش نقطة سيرفر، ومسار ملف مش endpoint.
func TestZ195NoRegressionOnThe194Cases(t *testing.T) {
	if itemWantsServer("اعمل package.json اسمه health-http-service فيه scripts") {
		t.Fatal("اسم الباكدج رجع يتحسب نقطة سيرفر")
	}
	if itemWantsServer("اعمل ملف src/server.js فيه الخدمة") {
		t.Fatal("مسار ملف رجع يتحسب طلب سيرفر")
	}
}

// z195: البناء التلقائي بيعرف Node، وبيقول «مش عارف» بدقة لما مفيش أمر بناء.
func TestZ195AutoBuildKnowsNode(t *testing.T) {
	dir := t.TempDir()
	if err := writeFileForTest(dir, "package.json", `{"name":"x","scripts":{"build":"node -e \"1\""}}`); err != nil {
		t.Fatal(err)
	}
	kind, argv := buildKind(dir)
	if kind != "node" || len(argv) < 3 || argv[len(argv)-1] != "build" {
		t.Fatalf("سكربت build ماتعرفش: %q %v", kind, argv)
	}
	noBuild := t.TempDir()
	if err := writeFileForTest(noBuild, "package.json", `{"name":"y"}`); err != nil {
		t.Fatal(err)
	}
	k2, _ := buildKind(noBuild)
	if k2 != "node-none" {
		t.Fatalf("مفيش سكربت build وكان المفروض node-none: %q", k2)
	}
	ab := buildOnly(noBuild)
	if !strings.Contains(ab.Note, "مفيش سكربت build") {
		t.Fatalf("الرسالة مش محددة: %q", ab.Note)
	}
	empty := t.TempDir()
	if ab2 := buildOnly(empty); !strings.Contains(ab2.Note, "مش عارف أبني") || !strings.Contains(ab2.Note, "مفيش go.mod") {
		t.Fatalf("رسالة المشروع المجهول غلط: %q", ab2.Note)
	}
	// مشروع Node حقيقي بسكربت build بيتنفذ فعلًا
	real := t.TempDir()
	if err := writeFileForTest(real, "package.json", `{"name":"z","scripts":{"build":"node -e \"require('fs').writeFileSync('built.txt','ok')\""}}`); err != nil {
		t.Fatal(err)
	}
	out := buildOnly(real)
	if !out.OK {
		t.Fatalf("بناء Node فشل: %+v", out)
	}
	if _, err := os.Stat(filepath.Join(real, "built.txt")); err != nil {
		t.Fatalf("أمر البناء ماتنفذش فعلًا: %v", err)
	}
}
