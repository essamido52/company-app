package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// z128: سطور «خارج النطاق» واللغة غير المحددة وقصص المستخدم مش متطلبات، فالبوابة تعدّي.
func TestZ128OutOfScopeSpecLinesAreNotRequirements(t *testing.T) {
	dir := t.TempDir()
	spec := "# المواصفات\n" +
		"## المتطلبات\n" +
		"- دالة addSum بترجع المجموع في src/add.js\n" +
		"## خارج النطاق\n" +
		"- واجهة رسومية أو أزرار\n" +
		"- عمليات حسابية غير الجمع\n" +
		"- حفظ سجل العمليات\n" +
		"## ملاحظات\n" +
		"- لغة البرمجة وإطار العمل: غير محدد\n"
	if err := os.WriteFile(filepath.Join(dir, "SPEC.md"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	files := []srcFile{{Rel: "src/add.js", Ext: ".js", Lines: []string{"function addSum(a,b){return a+b}", "module.exports = {addSum}"}}}
	g := gatePlanMap(dir, files)
	if !g.Applicable {
		t.Fatalf("البوابة مش منطبقة: %s", g.Note)
	}
	if !g.Passed {
		t.Fatalf("سطور خارج النطاق اتحسبت متطلبات: %+v", g.Findings)
	}
}

// z128: فاصل الـ45 ثانية بيتخزن في الملف، فبيفضل مطبق بعد أي إعادة تشغيل.
func TestZ128FreeModelGapIsPersisted(t *testing.T) {
	g, _ := engGW(t, buildLLM(nil))
	g.Providers = []Provider{pollinationsDefault()}
	rel, _, err := g.pollAcquire(context.Background())
	if err != nil {
		t.Fatalf("أول نداء اترفض: %v", err)
	}
	rel()
	var s pollSaved
	if err := readJSON(g.pollFile(), &s); err != nil {
		t.Fatalf("ملف الحالة مش مقروء: %v", err)
	}
	if s.LastStart == 0 {
		t.Fatal("last_start مش متخزن، يعني الفاصل مش هيتطبق بعد إعادة التشغيل")
	}
}
