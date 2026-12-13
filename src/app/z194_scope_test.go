package app

import (
	"strings"
	"testing"
)

// z194: نقطة package.json اسمها فيه http مش نقطة سيرفر، ومطلوبش منها handler.
func TestZ194ConfigItemWithHTTPInItsNameIsNotAServerItem(t *testing.T) {
	item := "اعمل package.json اسمه health-http-service فيه scripts"
	if itemWantsServer(item) {
		t.Fatal("اسم الباكدج خلّى النقطة تتحسب سيرفر")
	}
	files := []fileOut{{Path: "package.json", Content: `{"name":"health-http-service","scripts":{"test":"node --test"}}`}}
	if why := helloWorldViolation(item, files); why != "" {
		t.Fatalf("نقطة إعدادات اترفضت لطلب handler: %s", why)
	}
	if why := itemScopeViolation(item, files); why != "" {
		t.Fatalf("نقطة إعدادات اترفضت لنطاق: %s", why)
	}
}

// z194: نقطة ملف تست لمعالج /health بيرد بـhttptest — الكود ده سليم ومش محتاج ListenAndServe.
func TestZ194TestItemUsingHttptestIsAccepted(t *testing.T) {
	item := "اكتب main_test.go يختبر معالج /health"
	files := []fileOut{{Path: "main_test.go", Content: "package main\n\nimport (\n\t\"net/http/httptest\"\n\t\"testing\"\n)\n\nfunc TestHealth(t *testing.T) {\n\tr := httptest.NewRecorder()\n\t_ = r\n}\n"}}
	if why := helloWorldViolation(item, files); why != "" {
		t.Fatalf("نقطة تست اترفضت لأن مفيش handler: %s", why)
	}
}

// z194: مسار الملف src/server.js مش مسار endpoint.
func TestZ194FilePathIsNotAnEndpoint(t *testing.T) {
	item := "اعمل ملف src/server.js فيه الخدمة"
	if itemWantsServer(item) {
		t.Fatal("مسار ملف اتحسب طلب سيرفر")
	}
	if m := endpointRe.FindString(item); m != "" {
		t.Fatalf("مسار ملف اتحسب endpoint: %q", m)
	}
	if m := endpointRe.FindString("اعمل endpoint /health بيرجع ok"); m == "" {
		t.Fatal("endpoint حقيقي ماتقراش")
	}
}

// z194: نقط 169 اللي كانت بتفشل لسه بتترفض (Hello World، وسيرفر بره النطاق).
func TestZ194TheRealProblemsAreStillRefused(t *testing.T) {
	hello := []fileOut{{Path: "main.go", Content: "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"Hello, World!\") }\n"}}
	if why := helloWorldViolation("اعمل endpoint /health بيرجع ok", hello); why == "" {
		t.Fatal("Hello World عدّى لنقطة endpoint")
	}
	srv := []fileOut{{Path: "main.go", Content: "package main\n\nimport \"net/http\"\n\nfunc main() { http.ListenAndServe(\":8080\", nil) }\n"}}
	if why := itemScopeViolation("اكتب ملف go.mod فيه اسم الموديول", srv); why == "" {
		t.Fatal("سيرفر بره نطاق النقطة عدّى")
	}
	skipped := gateTrivial([]srcFile{{Rel: "main_test.go", Ext: ".go", IsTest: true,
		Lines: []string{"package main", "func TestX(t *testing.T) {", "\tt.Skip(\"later\")", "}"}}})
	if skipped.Passed || !strings.Contains(skipped.Findings[0].Msg, "متخطّاة") {
		t.Fatalf("t.Skip الدائم عدّى: %+v", skipped)
	}
}
