package app

import "testing"

// 154: السطر تحت الرد بيظهر بس لما مزود المستخدم نفسه يتجرب ويفشل وبعدها
// مزود تاني يرد. لو مفيش محاولة فاشلة، أو اللي رد هو نفسه أول واحد اتجرب،
// مفيش اسم بديل وبالتالي مفيش سطر زيادة في الرد.
func TestFallbackFromOnlyAfterUserProviderFails(t *testing.T) {
	tried := []attemptLog{{Provider: "groq", Reason: "401"}, {Provider: "openrouter"}}
	if got := fallbackFrom(tried, "openrouter"); got != "groq" {
		t.Fatalf("بديل متوقع groq، جه %q", got)
	}
	if got := fallbackFrom(tried, "groq"); got != "" {
		t.Fatalf("مزود المستخدم رد بنفسه: المفروض مفيش بديل، جه %q", got)
	}
	if got := fallbackFrom(nil, "groq"); got != "" {
		t.Fatalf("من غير أي محاولة فاشلة المفروض مفيش بديل، جه %q", got)
	}
	if got := fallbackFrom([]attemptLog{{Provider: "groq"}}, "groq"); got != "" {
		t.Fatalf("محاولة ناجحة من الأول: المفروض مفيش بديل، جه %q", got)
	}
}
