package app

import (
	"strings"
	"testing"
)

// 199: القاعدة الأولى لازم تكون في البرومبت: التحقق بيرجع error، والتست بيتأكد إنه
// مش nil، وممنوع t.Errorf/Fatalf جوه الحالة السلبية.
func TestZ199NegativeCaseRuleIsInThePrompt(t *testing.T) {
	for _, want := range []string{
		"دالة التحقق ترجّع error",
		"ممنوع t.Errorf أو t.Fatalf جوه الحالة السلبية",
		"بتفشّل go test",
	} {
		if !strings.Contains(builderSystem, want) {
			t.Fatalf("قاعدة الحالة السلبية ناقصة من برومبت الباني: %q", want)
		}
	}
	if !strings.Contains(builderSystem, "مابيعرّفش نسخة منه جوه التست") {
		t.Fatal("قاعدة المعالج الحقيقي ناقصة من برومبت الباني")
	}
	if !strings.Contains(reviewerSystem, "المعالج أو الدالة الحقيقية") {
		t.Fatal("قاعدة المعالج الحقيقي ناقصة من برومبت المراجع")
	}
}

const goodNegTest = `package main

import "testing"

func checkStatus(got, want int) error {
	if got != want {
		return fmt.Errorf("status = %d, want %d", got, want)
	}
	return nil
}

func TestHealthHandlerRejectsUnexpectedStatus(t *testing.T) {
	if err := checkStatus(503, 200); err == nil {
		t.Fatal("التحقق مارجّعش error على حالة غلط")
	}
}
`

const badNegTest = `package main

import "testing"

func assertStatus(t *testing.T, got, want int) {
	t.Helper()
	if got != want {
		t.Errorf("status = %d, want %d", got, want)
	}
}

func TestHealthHandlerRejectsUnexpectedStatus(t *testing.T) {
	assertStatus(t, 503, 200)
}
`

// 199: النمط الصح يعدي، والنمط اللي فشّل go test يترفض بسبب مكتوب.
func TestZ199NegativeCasePatternAcceptedAndRejected(t *testing.T) {
	good := []fileOut{{Path: "main_test.go", Content: goodNegTest}}
	if why := negativeCaseStyleProblem(good); why != "" {
		t.Fatalf("النمط الصح اترفض: %s", why)
	}
	bad := []fileOut{{Path: "main_test.go", Content: badNegTest}}
	why := negativeCaseStyleProblem(bad)
	if why == "" {
		t.Fatal("النمط اللي بيفشّل go test عدّى من غير رفض")
	}
	for _, want := range []string{"TestHealthHandlerRejectsUnexpectedStatus", "t.Errorf", "error"} {
		if !strings.Contains(why, want) {
			t.Fatalf("سبب الرفض ناقص %q: %s", want, why)
		}
	}
	// ملف مش تست مايتفحصش
	if why := negativeCaseStyleProblem([]fileOut{{Path: "main.go", Content: badNegTest}}); why != "" {
		t.Fatalf("ملف مش تست اتفحص: %s", why)
	}
}

// 199: التست اللي بيعرّف نسخة من المعالج الحقيقي بيترفض.
func TestZ199HandlerCopyIsRejected(t *testing.T) {
	mainGo := "package main\n\nfunc healthHandler(w http.ResponseWriter, r *http.Request) {}\n"
	copyTest := "package main\n\nfunc testHealthHandler(w http.ResponseWriter, r *http.Request) {}\n"
	files := []fileOut{{Path: "main.go", Content: mainGo}, {Path: "main_test.go", Content: copyTest}}
	if why := handlerCopyProblem(files); why == "" {
		t.Fatal("نسخة معادة التعريف من المعالج عدّت")
	}
	// تست بينادي المعالج الحقيقي من غير ما يعرّف نسخة: مقبول
	okFiles := []fileOut{{Path: "main.go", Content: mainGo},
		{Path: "main_test.go", Content: "package main\n\nfunc TestHealth(t *testing.T) { _ = healthHandler }\n"}}
	if why := handlerCopyProblem(okFiles); why != "" {
		t.Fatalf("تست سليم اترفض: %s", why)
	}
}
