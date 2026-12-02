package app

// Built-in end-to-end self test: a tiny fixed project (Mo does not need to write a spec) that runs through the real models.

import (
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const selfSpec = `# تجربة النظام: دالة add

مشروع صغير بيجرب الشركة من الأول للآخر.

## الميزات
1. ملف calc.js فيه دالة add(a, b) بتجمع رقمين وترجّع الناتج. لو أي قيمة مش رقم ترمي Error.
2. اختبارات حقيقية في calc.test.js بتستخدم node:test و node:assert: add(2,3)=5، add(-1,1)=0، وإن النص بيرمي خطأ.
3. ملف package.json فيه "scripts": {"test": "node --test"} من غير مكتبات خارجية.

## معيار القبول
npm test يعدّي.
`

const selfPlan = `# المرحلة 1: الحاسبة
## خطوة 1: الدالة والاختبارات
1. اعمل package.json وcalc.js (دالة add) وcalc.test.js باختبارات حقيقية حسب المواصفات. معيار القبول: npm test يعدّي.
`

func (g *Gateway) registerSelftest(mux *http.ServeMux) {
	mux.HandleFunc("/api/selftest", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" && r.Method != "GET" {
			writeErr(w, 405, "POST or GET")
			return
		}
		if g.Mem == nil {
			writeErr(w, 500, "الذاكرة مش شغالة")
			return
		}
		name := "selftest-" + time.Now().Format("20060102-150405")
		dir := filepath.Join(g.P.Root, "projects", name)
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "SPEC.md"), []byte(selfSpec), 0o644)
		os.WriteFile(filepath.Join(dir, ".spec-approved"), []byte(specHash([]byte(selfSpec))), 0o644)
		os.WriteFile(filepath.Join(dir, "PLAN.md"), []byte(selfPlan), 0o644)
		if _, _, _, err := g.Mem.ImportPlan(name, selfPlan); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		if err := g.engine().Start(name); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		jsonOut(w, map[string]string{"project": name, "ok": "التجربة بدأت. افتح التشغيل المباشر وشوف المشروع " + name + " أو استنى لحد ما الحالة تبقى done: " + "/api/run/state?project=" + name})
	})
}
