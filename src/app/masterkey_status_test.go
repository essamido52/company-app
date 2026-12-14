package app

// z245: حالة مفتاح التشفير على الشاشة: هل هو محمي بالجهاز، وليه اتولد من جديد.
// الرسالة دي هي الفرق بين مستخدم فاهم إن مفاتيحه مش هتنفع على جهاز تاني، ومستخدم
// بيفتكر البرنامج بايظ.

import (
	"encoding/json"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

func TestMasterKeyStatusSaysWhetherItIsBoundToThisMachine(t *testing.T) {
	g := testGW(t)
	MasterKeyResetReason = ""
	defer func() { MasterKeyResetReason = "" }()

	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, localReq("GET", "http://127.0.0.1/api/masterkey/status", nil))
	if rec.Code != 200 {
		t.Fatalf("الحالة مش متاحة: %d %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("رد غير مفهوم: %s", rec.Body.String())
	}
	for _, k := range []string{"protected", "dpapi", "exists", "path", "reason"} {
		if _, ok := out[k]; !ok {
			t.Fatalf("الحالة ناقصة %q: %v", k, out)
		}
	}
	if p, _ := out["path"].(string); !strings.HasSuffix(p, "master.key") {
		t.Fatalf("المسار المعروض مش مسار مفتاح التشفير: %q", p)
	}
	// z247: DPAPI موجود على ويندوز بس. التست بيقارن بالمنصة اللي بيشتغل عليها،
	// مش بيفترض إن لينكس هي الحالة الوحيدة.
	wantDPAPI := runtime.GOOS == "windows"
	if got, _ := out["dpapi"].(bool); got != wantDPAPI {
		t.Fatalf("dpapi=%v على %s، والمتوقع %v", got, runtime.GOOS, wantDPAPI)
	}

	// بعد إعادة توليد المفتاح، السبب بيظهر بالكلام اللي المستخدم يفهمه
	MasterKeyResetReason = "المفاتيح مربوطة بالجهاز. لو غيّرت الجهاز أو أعدت تثبيت ويندوز، لازم تدخل المفاتيح تاني."
	rec = httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, localReq("GET", "http://127.0.0.1/api/masterkey/status", nil))
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if !strings.Contains(out["reason"].(string), "مربوطة بالجهاز") {
		t.Fatalf("السبب مش ظاهر: %v", out)
	}
}
