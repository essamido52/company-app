package app

// z242: شكل المفتاح بيتفحص قبل الحفظ، والرسالة بتقول المتوقع بالظبط.
//
// المفتاح الغلط (ناقص حرف، أو فيه مسافة من اللصق، أو مفتاح مزود تاني) كان بيتحفظ
// وبعدها يفشل في نص شغل، والمستخدم مش عارف السبب. الرسالة هنا بتقول المتوقع
// ومابتعرضش المفتاح نفسه أبدًا.

import "strings"

// keyShapeProblem بيرجّع سبب الرفض، أو فاضي لو الشكل مقبول أو المزود مش معروف لنا.
func keyShapeProblem(p Provider, key string, extra map[string]string) string {
	k := strings.TrimSpace(key)
	if k == "" {
		return "اكتب المفتاح الأول."
	}
	if p.Keyless {
		return ""
	}
	if strings.ContainsAny(k, " \t\r\n") {
		return "المفتاح فيه مسافة أو سطر جديد — انسخه لوحده من صفحة المزود."
	}
	switch p.ID {
	case "openrouter":
		if !strings.HasPrefix(k, "sk-or-v1-") {
			return "مفتاح OpenRouter بيبدأ بـ sk-or-v1- . اللي عندك مش بالشكل ده."
		}
	case "groq":
		if !strings.HasPrefix(k, "gsk_") {
			return "مفتاح Groq بيبدأ بـ gsk_ ."
		}
	case "cerebras":
		if !strings.HasPrefix(k, "csk-") {
			return "مفتاح Cerebras بيبدأ بـ csk- ."
		}
	case "google":
		if !strings.HasPrefix(k, "AIza") {
			return "مفتاح Google AI Studio بيبدأ بـ AIza ."
		}
	case "nvidia":
		if !strings.HasPrefix(k, "nvapi-") {
			return "مفتاح NVIDIA NIM بيبدأ بـ nvapi- ."
		}
	case "huggingface":
		if !strings.HasPrefix(k, "hf_") {
			return "مفتاح Hugging Face بيبدأ بـ hf_ ."
		}
	case "cloudflare":
		if strings.TrimSpace(extra["account_id"]) == "" {
			return "Cloudflare محتاج حقلين: التوكن و account_id . اكتب الـaccount_id الأول."
		}
		if len(k) < 20 {
			return "توكن Cloudflare أقصر من المتوقع — انسخه كامل."
		}
	case "mistral":
		if len(k) < 24 {
			return "مفتاح Mistral ٢٤ حرف على الأقل — اللي عندك ناقص."
		}
	}
	return ""
}
